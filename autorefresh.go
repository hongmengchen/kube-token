package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const autoRefreshFailureThrottle = 2 * time.Minute

type autoRefreshState struct {
	LastRunAt     int64  `json:"lastRunAt"`
	LastSuccessAt int64  `json:"lastSuccessAt"`
	LastStatus    string `json:"lastStatus"`
	LastMessage   string `json:"lastMessage"`
}

func autoRefreshStatePath() (string, error) {
	config, err := vaultConfigPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(config), "auto-refresh.json"), nil
}

func readAutoRefreshState() (autoRefreshState, error) {
	var state autoRefreshState
	path, err := autoRefreshStatePath()
	if err != nil {
		return state, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return autoRefreshState{}, err
	}
	return state, nil
}

func runAutoRefresh() int {
	cfg, err := loadVaultConfig()
	if err == nil && (cfg == nil || !cfg.AutoUpdate) {
		return 0
	}
	state, stateErr := readAutoRefreshState()
	if stateErr != nil {
		fmt.Fprintln(os.Stderr, "无法读取自动刷新状态")
		return 1
	}
	if state.LastStatus == "failed" && time.Since(time.UnixMilli(state.LastRunAt)) < autoRefreshFailureThrottle {
		return 0
	}
	message, code := "", 0
	if err != nil {
		message, code = "无法读取 Vault 配置", 1
	} else {
		entries, _ := scanEntries()
		entry, ok := autoTargetEntry(entries, cfg)
		if !ok {
			message, code = "找不到配置的 kubeconfig 目标", 1
		} else if !entry.HasExp || !autoDue(entry, time.Now()) {
			return 0
		} else {
			message, code = autoRefreshEntry(cfg, entry)
		}
	}
	state.LastRunAt = time.Now().UnixMilli()
	state.LastMessage = message
	state.LastStatus = "failed"
	if code == 0 {
		state.LastStatus = "refreshed"
		state.LastSuccessAt = state.LastRunAt
	}
	path, err := autoRefreshStatePath()
	if err != nil {
		return 1
	}
	data, _ := json.Marshal(state)
	if err := writeLocalState(path, data); err != nil {
		fmt.Fprintln(os.Stderr, "无法保存自动刷新状态")
		return 1
	}
	fmt.Println(message)
	return code
}

func autoRefreshEntry(cfg *vaultConfig, entry Entry) (string, int) {
	if cfg.Addr == "" || cfg.Secret.Path == "" {
		return "请先配置 Vault 地址与密钥路径", 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var token string
	var err error
	if findVaultCLI() != "" {
		token, err = vaultFetchTokenCLIContext(ctx, cfg)
	} else if session := loadVaultSession(cfg); session != nil {
		token, err = vaultFetchTokenWithSession(ctx, cfg, *session)
	} else {
		err = errNoVaultSession
	}
	if errors.Is(err, errNoVaultSession) || isVaultAuthError(err) {
		return "Vault 登录已失效或没有读取权限，请重新登录并检查权限", 1
	}
	if ctx.Err() != nil {
		return "从 Vault 获取凭据超时", 1
	}
	if err != nil {
		return "无法从 Vault 获取凭据，请检查登录、连接或密钥路径", 1
	}
	if _, err := applyToken(entry, token); err != nil {
		return "无法写入 kubeconfig，请检查目标是否已变化或文件是否可写", 1
	}
	if _, err := verifyEntry(entry, token); err != nil {
		return "已写入并备份 kubeconfig，集群验证失败", 2
	}
	return "已刷新凭据，集群验证通过", 0
}

func unixMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func writeLocalState(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".kube-token-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
