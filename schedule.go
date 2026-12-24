package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const refreshScheduleNote = "当前用户登录时，每分钟检查一次。"

func runSchedule(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "用法：kube-token schedule install|remove|status")
		return 2
	}
	installed, err := refreshSchedule(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if installed {
		fmt.Println("已安装 Windows 定时刷新。" + refreshScheduleNote)
	} else {
		fmt.Println("未安装 Windows 定时刷新。")
	}
	return 0
}

func refreshSchedule(action string) (bool, error) {
	if runtime.GOOS != "windows" {
		return false, errors.New("定时任务管理仅支持 Windows")
	}
	account, err := user.Current()
	if err != nil || account.Uid == "" {
		return false, errors.New("无法识别当前 Windows 用户")
	}
	systemRoot := os.Getenv("SystemRoot")
	if !filepath.IsAbs(systemRoot) {
		return false, errors.New("找不到 Windows 任务计划程序")
	}
	command := filepath.Join(systemRoot, "System32", "schtasks.exe")
	name := "Kube Token Refresh " + account.Uid
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, command, args...)
		hideWindow(cmd)
		return cmd.Run()
	}
	switch action {
	case "status":
		err := run("/query", "/tn", name, "/xml")
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || ctx.Err() != nil) {
			return false, errors.New("无法查询 Windows 定时刷新")
		}
		return err == nil, nil
	case "install":
		config, err := vaultConfigPath()
		if err != nil {
			return false, err
		}
		exe, err := os.Executable()
		if err != nil {
			return false, err
		}
		// The active HD plugin directory can be removed during a plugin update.
		runner := filepath.Join(filepath.Dir(config), "scheduler", "kube-token.exe")
		binary, err := os.ReadFile(exe)
		if err != nil {
			return false, errors.New("无法读取当前 kube-token 程序")
		}
		if err := writeLocalState(runner, binary); err != nil {
			return false, errors.New("无法更新定时刷新程序，请确认没有任务在运行后重试")
		}
		file, err := os.CreateTemp("", "kube-token-task-*.xml")
		if err != nil {
			return false, err
		}
		defer os.Remove(file.Name())
		_, writeErr := file.WriteString(refreshTaskXML(account.Uid, runner, time.Now().Add(time.Minute)))
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return false, err
		}
		if err := run("/create", "/tn", name, "/xml", file.Name(), "/f"); err != nil {
			return false, errors.New("无法安装 Windows 定时刷新，请检查当前用户的任务计划权限")
		}
		return true, nil
	case "remove":
		if err := run("/query", "/tn", name, "/xml"); err == nil {
			if err := run("/delete", "/tn", name, "/f"); err != nil {
				return true, errors.New("无法移除 Windows 定时刷新")
			}
		} else {
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || ctx.Err() != nil {
				return false, errors.New("无法查询 Windows 定时刷新")
			}
		}
		return false, nil
	default:
		return false, errors.New("用法：kube-token schedule install|remove|status")
	}
}

func refreshTaskXML(sid, runner string, start time.Time) string {
	var command strings.Builder
	_ = xml.EscapeText(&command, []byte(runner))
	var principal strings.Builder
	_ = xml.EscapeText(&principal, []byte(sid))
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><TimeTrigger>
    <Repetition><Interval>PT1M</Interval></Repetition>
    <StartBoundary>%s</StartBoundary>
  </TimeTrigger></Triggers>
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
  <Actions Context="User"><Exec><Command>%s</Command><Arguments>refresh --if-expiring</Arguments></Exec></Actions>
</Task>
`, start.Format(time.RFC3339), principal.String(), command.String())
}
