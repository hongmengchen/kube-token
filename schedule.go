package main

import (
	"bytes"
	"context"
	"encoding/binary"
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
	"unicode/utf16"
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
	runOutput := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, command, args...)
		hideWindow(cmd)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		err := cmd.Run()
		return strings.TrimSpace(out.String()), err
	}
	run := func(args ...string) error {
		_, err := runOutput(args...)
		return err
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
		xmlText := refreshTaskXML(account.Uid, runner, time.Now().Add(time.Minute))
		_, writeErr := file.Write(encodeUTF16LEWithBOM(xmlText))
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return false, err
		}
		if output, err := runOutput("/create", "/tn", name, "/xml", file.Name(), "/f"); err != nil {
			if output != "" {
				return false, fmt.Errorf("无法安装 Windows 定时刷新：%s", strings.Join(strings.Fields(output), " "))
			}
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

// encodeUTF16LEWithBOM encodes XML for Windows schtasks.exe, which rejects
// UTF-8 files declaring encoding="UTF-8" with "unable to switch the encoding".
func encodeUTF16LEWithBOM(s string) []byte {
	units := utf16.Encode([]rune(s))
	buf := make([]byte, 2+len(units)*2)
	buf[0] = 0xFF
	buf[1] = 0xFE
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2+i*2:], u)
	}
	return buf
}

func refreshTaskXML(sid, runner string, start time.Time) string {
	var command strings.Builder
	_ = xml.EscapeText(&command, []byte(runner))
	var principal strings.Builder
	_ = xml.EscapeText(&principal, []byte(sid))
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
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
