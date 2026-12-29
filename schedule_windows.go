package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

const (
	taskUpdate         = 4
	taskCreateOrUpdate = 6
	interactiveToken   = 3
)

type windowsRegistry struct {
	folder    *ole.IDispatch
	name, sid string
}

func comCode(err error) uint32 {
	var e *ole.OleError
	if errors.As(err, &e) {
		// Automation wraps the scheduler's original HRESULT in DISP_E_EXCEPTION.
		if ex, ok := e.SubError().(ole.EXCEPINFO); ok && ex.SCODE() != 0 {
			return ex.SCODE()
		}
		return uint32(e.Code())
	}
	return 0
}

func (r windowsRegistry) lookup() (string, error) {
	task, err := oleutil.CallMethod(r.folder, "GetTask", r.name)
	if err != nil {
		if comCode(err) == 0x80070002 {
			return "", nil
		}
		return "", fmt.Errorf("无法查询 Windows 定时任务 (0x%08x)", comCode(err))
	}
	defer task.Clear()
	data, err := oleutil.GetProperty(task.ToIDispatch(), "Xml")
	if err != nil {
		return "", errors.New("无法获取定时任务定义")
	}
	defer data.Clear()
	return data.ToString(), nil
}

func (r windowsRegistry) register(text string, create bool) error {
	flags := taskUpdate
	if create {
		flags = taskCreateOrUpdate
	}
	// TASK_UPDATE cannot recreate a task concurrently removed by its owner.
	task, err := oleutil.CallMethod(r.folder, "RegisterTask", r.name, text, flags, r.sid, nil, interactiveToken, nil)
	if err != nil {
		return fmt.Errorf("无法更新 Windows 定时刷新 (0x%08x)，请检查当前用户的任务计划权限", comCode(err))
	}
	task.Clear()
	return nil
}
func (r windowsRegistry) remove() error {
	res, err := oleutil.CallMethod(r.folder, "DeleteTask", r.name, 0)
	if err != nil && comCode(err) != 0x80070002 {
		return errors.New("无法移除 Windows 定时刷新")
	}
	if res != nil {
		res.Clear()
	}
	return nil
}

func withTaskFolder(fn func(*ole.IDispatch) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil && comCode(err) != 1 {
		return errors.New("无法初始化 Windows 任务计划程序")
	}
	defer ole.CoUninitialize()
	unknown, err := oleutil.CreateObject("Schedule.Service")
	if err != nil {
		return errors.New("找不到 Windows 任务计划程序")
	}
	defer unknown.Release()
	service, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return errors.New("无法访问 Windows 任务计划程序")
	}
	defer service.Release()
	conn, err := oleutil.CallMethod(service, "Connect")
	if err != nil {
		return errors.New("无法连接 Windows 任务计划程序")
	}
	conn.Clear()
	folder, err := oleutil.CallMethod(service, "GetFolder", `\`)
	if err != nil {
		return errors.New("无法访问定时任务目录")
	}
	defer folder.Clear()
	return fn(folder.ToIDispatch())
}

func manageWindowsTask(action string) (info scheduleInfo, err error) {
	account, err := user.Current()
	if err != nil || account.Uid == "" {
		return info, errors.New("无法识别当前 Windows 用户")
	}
	source, err := os.Executable()
	if err != nil {
		return info, err
	}
	config, err := vaultConfigPath()
	if err != nil {
		return info, err
	}
	dir := filepath.Join(filepath.Dir(config), "scheduler")
	err = withTaskFolder(func(folder *ole.IDispatch) error {
		registry := windowsRegistry{folder, "Kube Token Refresh " + account.Uid, account.Uid}
		s := scheduler{registry, account.Uid, dir, source}
		var opErr error
		info, opErr = s.manage(action, func() time.Time { return scheduleTime(time.Now()) })
		return opErr
	})
	return info, err
}

func refreshSchedule(action string) (scheduleInfo, error) {
	switch action {
	case "install", "remove", "status":
		return manageWindowsTask(action)
	default:
		return scheduleInfo{}, errors.New(scheduleUsage)
	}
}

// Recalculate only on a local configuration/token change or a scheduled run.
// Never install a task implicitly or poll an absent task.
func syncRefreshSchedule(afterRun bool) error {
	config, err := vaultConfigPath()
	if err != nil {
		return err
	}
	runner := filepath.Join(filepath.Dir(config), "scheduler", schedulerCLI)
	if _, err = os.Stat(runner); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.EqualFold(self, runner) != afterRun {
		return nil
	}
	_, err = manageWindowsTask("rearm")
	return err
}
