package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	schedulerCLI    = "kube-token.exe"
	schedulerGUI    = "kube-token-refresh.exe"
	schedulerScript = "refresh.vbs"
	scheduleUsage   = "用法：kube-token schedule install|remove|status"
)

type scheduleInfo struct {
	Installed bool  `json:"installed"`
	Legacy    bool  `json:"legacy"`
	Enabled   bool  `json:"enabled"`
	NextRunAt int64 `json:"nextRunAt"`
}

func runSchedule(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, scheduleUsage)
		return 2
	}
	info, err := refreshSchedule(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	switch {
	case !info.Installed:
		fmt.Println("未安装 Windows 定时刷新。")
	case info.Legacy:
		fmt.Println("已安装旧版定时任务。请执行 kube-token schedule install 改用无窗口、按到期时间刷新。")
	case !info.Enabled:
		fmt.Println("Windows 定时刷新任务已禁用。")
	case info.NextRunAt == 0:
		fmt.Println("已安装 Windows 无窗口定时刷新。等待启用自动刷新并配置可判断到期时间的目标。")
	default:
		fmt.Printf("已安装 Windows 无窗口定时刷新。下次计划时间 %s。\n", time.UnixMilli(info.NextRunAt).Local().Format("2006-01-02 15:04:05"))
	}
	return 0
}

// Only a known, opted-in expiry arms the timer. The minute repetition is a
// recovery path for an interrupted worker. On a normal run the first trigger
// moves forward before it can repeat.
func nextRefresh(now time.Time, entry Entry, enabled bool, state autoRefreshState) time.Time {
	if !enabled || entry.HasExec || !entry.HasExp || entry.Expiry.IsZero() {
		return time.Time{}
	}
	next := entry.Expiry.Add(-autoRefreshWindow)
	// A freshly issued short-lived token should not produce a tight refresh loop.
	if state.LastSuccessAt > 0 {
		success := time.UnixMilli(state.LastSuccessAt)
		if success.Before(entry.Expiry) && !success.After(now) {
			half := success.Add(entry.Expiry.Sub(success) / 2)
			if next.Before(half) {
				next = half
			}
		}
	}
	if !next.After(now) {
		wait := time.Minute
		if remaining := entry.Expiry.Sub(now); remaining > 0 && remaining < 2*wait {
			wait = max(5*time.Second, remaining/2)
		}
		next = now.Add(wait)
	}
	if state.LastStatus == "failed" && state.LastRunAt > 0 {
		retry := time.UnixMilli(state.LastRunAt).Add(autoRefreshFailureThrottle)
		if retry.After(next) && !retry.After(now.Add(autoRefreshFailureThrottle)) {
			next = retry
		}
	}
	return next.Add(time.Second - time.Nanosecond).Truncate(time.Second).UTC()
}

func scheduleTime(now time.Time) time.Time {
	cfg, err := loadVaultConfig()
	if err != nil {
		return now.Add(autoRefreshFailureThrottle)
	}
	if cfg == nil || !cfg.AutoUpdate {
		return time.Time{}
	}
	entries, issues := scanEntries()
	entry, ok := autoTargetEntry(entries, cfg)
	if !ok && len(issues) > 0 {
		return now.Add(autoRefreshFailureThrottle)
	}
	state, _ := readAutoRefreshState()
	return nextRefresh(now, entry, ok, state)
}

type taskAction struct {
	Command   string `xml:"Command"`
	Arguments string `xml:"Arguments"`
}

func launchAction(dir string) (taskAction, error) {
	if len(nativeLauncher) > 0 {
		return taskAction{Command: filepath.Join(dir, schedulerGUI)}, nil
	}
	root := os.Getenv("SystemRoot")
	if !filepath.IsAbs(root) {
		return taskAction{}, errors.New("找不到 Windows 系统目录")
	}
	host := filepath.Join(root, "System32", "wscript.exe")
	if _, err := os.Stat(host); err != nil {
		return taskAction{}, errors.New("找不到 Windows 脚本宿主，请安装含原生启动器的发行版")
	}
	return taskAction{host, `//B //NoLogo "` + filepath.Join(dir, schedulerScript) + `"`}, nil
}

// Fixed command and relative location for unbundled source builds. Never
// interpolate configuration or input into the script.
const schedulerVBS = `Option Explicit
Dim shell, files, runner, rc
Set shell = CreateObject("WScript.Shell")
Set files = CreateObject("Scripting.FileSystemObject")
runner = files.BuildPath(files.GetParentFolderName(WScript.ScriptFullName), "kube-token.exe")
rc = shell.Run(Chr(34) & runner & Chr(34) & " refresh --if-expiring", 0, True)
WScript.Quit rc
`

func refreshTaskXML(sid string, action taskAction, start time.Time) string {
	escape := func(s string) string {
		var buf strings.Builder
		_ = xml.EscapeText(&buf, []byte(s))
		return buf.String()
	}
	trigger := ""
	if !start.IsZero() {
		trigger = fmt.Sprintf(`<TimeTrigger>
    <Repetition><Interval>PT1M</Interval></Repetition>
    <StartBoundary>%s</StartBoundary>
  </TimeTrigger>`, start.UTC().Format(time.RFC3339))
	}
	args := ""
	if action.Arguments != "" {
		args = "<Arguments>" + escape(action.Arguments) + "</Arguments>"
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers>%s</Triggers>
  <Principals><Principal id="User">
    <UserId>%s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel>
  </Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT2M</ExecutionTimeLimit>
  </Settings>
  <Actions Context="User"><Exec><Command>%s</Command>%s</Exec></Actions>
</Task>
`, trigger, escape(sid), escape(action.Command), args)
}

type taskDefinition struct {
	Actions  []taskAction `xml:"Actions>Exec"`
	Boundary string       `xml:"Triggers>TimeTrigger>StartBoundary"`
	Enabled  *bool        `xml:"Settings>Enabled"`
}

func parseTask(text string) (taskDefinition, error) {
	var task taskDefinition
	dec := xml.NewDecoder(strings.NewReader(text))
	// Task Scheduler's COM string has already been converted from UTF-16.
	dec.CharsetReader = func(encoding string, r io.Reader) (io.Reader, error) {
		if !strings.EqualFold(encoding, "utf-16") {
			return nil, errors.New("任务定义编码错误")
		}
		return r, nil
	}
	err := dec.Decode(&task)
	return task, err
}

func (task taskDefinition) info() scheduleInfo {
	info := scheduleInfo{Installed: true, Enabled: task.Enabled == nil || *task.Enabled}
	if len(task.Actions) == 1 {
		info.Legacy = strings.EqualFold(filepath.Base(task.Actions[0].Command), schedulerCLI)
	}
	if t, err := time.Parse(time.RFC3339, task.Boundary); err == nil {
		info.NextRunAt = t.UnixMilli()
	} else if t, err := time.ParseInLocation("2006-01-02T15:04:05", task.Boundary, time.Local); err == nil {
		info.NextRunAt = t.UnixMilli()
	}
	return info
}

type taskRegistry interface {
	lookup() (string, error)     // empty if absent
	register(string, bool) error // true only for explicit install
	remove() error
}

type scheduler struct {
	registry         taskRegistry
	sid, dir, source string
}

func (s scheduler) manage(action string, next func() time.Time) (scheduleInfo, error) {
	var info scheduleInfo
	taskXML, err := s.registry.lookup()
	if err != nil {
		return info, err
	}
	var task taskDefinition
	if taskXML != "" {
		task, err = parseTask(taskXML)
		if err != nil {
			return info, errors.New("无法读取现有定时任务定义")
		}
		info = task.info()
	}
	switch action {
	case "status":
		return info, nil
	case "remove":
		if info.Installed {
			if err := s.registry.remove(); err != nil {
				return info, err
			}
		}
		// Never recursively remove a user directory or delete a different file.
		return scheduleInfo{}, removeScheduledFiles(s.dir)
	case "rearm":
		if !info.Installed || !info.Enabled || info.Legacy || len(task.Actions) != 1 {
			return info, nil
		}
	case "install":
	default:
		return info, errors.New(scheduleUsage)
	}
	launch, err := launchAction(s.dir)
	if err != nil {
		return info, err
	}
	if action == "rearm" {
		current := task.Actions[0]
		if !strings.EqualFold(current.Command, launch.Command) || current.Arguments != launch.Arguments {
			return info, nil
		}
	}
	var undo []func() error
	if action == "install" {
		binary, err := os.ReadFile(s.source)
		if err != nil {
			return info, errors.New("无法读取当前 kube-token 程序")
		}
		name, helper := schedulerGUI, nativeLauncher
		if len(helper) == 0 {
			name, helper = schedulerScript, []byte(schedulerVBS)
		}
		for _, f := range []struct {
			name string
			data []byte
		}{{name, helper}, {schedulerCLI, binary}} {
			rollback, e := replaceScheduleFile(filepath.Join(s.dir, f.name), f.data)
			if e != nil {
				return info, errors.Join(e, rollbackFiles(undo))
			}
			if rollback != nil {
				undo = append(undo, rollback)
			}
		}
	}
	start := next()
	if action == "rearm" && info.NextRunAt == unixMillis(start.Truncate(time.Second)) {
		return info, nil
	}
	if err := s.registry.register(refreshTaskXML(s.sid, launch, start), action == "install"); err != nil {
		return info, errors.Join(err, rollbackFiles(undo))
	}
	if action == "install" && len(nativeLauncher) > 0 {
		_ = os.Remove(filepath.Join(s.dir, schedulerScript))
	}
	return scheduleInfo{Installed: true, Enabled: true, NextRunAt: unixMillis(start.Truncate(time.Second))}, nil
}

func replaceScheduleFile(path string, data []byte) (func() error, error) {
	old, err := os.ReadFile(path)
	missing := errors.Is(err, os.ErrNotExist)
	if !missing && err != nil {
		return nil, errors.New("无法读取定时刷新程序")
	}
	if !missing && bytes.Equal(data, old) {
		return nil, nil
	}
	if err := writeLocalState(path, data); err != nil {
		return nil, errors.New("无法更新定时刷新程序，请确认任务已结束后重试")
	}
	return func() error {
		if missing {
			return os.Remove(path)
		}
		return writeLocalState(path, old)
	}, nil
}

func rollbackFiles(undo []func() error) error {
	var failure error
	for i := len(undo) - 1; i >= 0; i-- {
		if undo[i]() != nil {
			failure = errors.New("恢复旧定时刷新程序失败，请重新安装任务")
		}
	}
	return failure
}

func removeScheduledFiles(dir string) error {
	var failure error
	for _, name := range []string{schedulerScript, schedulerGUI, schedulerCLI} {
		err := os.Remove(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failure = errors.New("任务已移除，定时刷新程序仍在使用中，请稍后再次执行 schedule remove")
		}
	}
	_ = os.Remove(dir) // only succeeds if empty
	return failure
}
