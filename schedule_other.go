//go:build !windows

package main

import "errors"

func refreshSchedule(action string) (scheduleInfo, error) {
	return scheduleInfo{}, errors.New("定时任务管理仅支持 Windows")
}
func syncRefreshSchedule(bool) error { return nil }
