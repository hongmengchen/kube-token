package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type rpcRequest struct {
	Protocol int               `json:"protocol"`
	ID       any               `json:"id"`
	Method   string            `json:"method"`
	Args     []json.RawMessage `json:"args"`
}

type rpcResponse struct {
	Protocol int    `json:"protocol"`
	ID       any    `json:"id"`
	Value    any    `json:"value,omitempty"`
	Error    string `json:"error,omitempty"`
}

func runHDService(in io.Reader, out io.Writer) int {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{Protocol: 2, Error: "请求 JSON 无效"})
			continue
		}
		if req.Protocol != 2 {
			_ = enc.Encode(rpcResponse{Protocol: 2, ID: req.ID, Error: "不支持的协议版本"})
			continue
		}
		if req.Method == "$hello" {
			_ = enc.Encode(rpcResponse{Protocol: 2, ID: req.ID, Value: map[string]any{"protocol": 2, "id": "kube-token"}})
			continue
		}
		val, err := handleHDMethod(req.Method, req.Args)
		if err != nil {
			_ = enc.Encode(rpcResponse{Protocol: 2, ID: req.ID, Error: err.Error()})
			continue
		}
		_ = enc.Encode(rpcResponse{Protocol: 2, ID: req.ID, Value: val})
	}
	return 0
}

func findKubeEntry(file, user string) (Entry, error) {
	entries, _ := scanEntries()
	for _, e := range entries {
		if sameFile(e.File, file) && e.User == user {
			return e, nil
		}
	}
	return Entry{}, errors.New("未找到对应的 kubeconfig 条目")
}

func handleHDMethod(method string, args []json.RawMessage) (any, error) {
	switch method {
	case "list":
		entries, scanErrs := scanEntries()
		rows := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			expLabel, soon, expired := expiryLabel(e)
			masked := ""
			if e.HasToken() {
				masked = maskToken(e.Token)
			}
			rows = append(rows, map[string]any{
				"file":        e.File,
				"user":        e.User,
				"contexts":    e.Contexts,
				"cluster":     e.Cluster,
				"server":      e.Server,
				"namespace":   e.Namespace,
				"hasToken":    e.HasToken(),
				"tokenMasked": masked,
				"hasExec":     e.HasExec,
				"isCurrent":   e.IsCurrent,
				"expiryLabel": expLabel,
				"soon":        soon,
				"expired":     expired,
			})
		}
		errStrings := make([]string, 0, len(scanErrs))
		for _, err := range scanErrs {
			errStrings = append(errStrings, err.Error())
		}
		return map[string]any{
			"version": version,
			"entries": rows,
			"errors":  errStrings,
		}, nil

	case "setToken":
		if len(args) == 0 {
			return nil, errors.New("缺少参数")
		}
		var input struct {
			File     string `json:"file"`
			User     string `json:"user"`
			Token    string `json:"token"`
			NoVerify bool   `json:"noVerify"`
		}
		if err := json.Unmarshal(args[0], &input); err != nil {
			return nil, errors.New("参数格式无效")
		}
		tok := strings.TrimSpace(input.Token)
		if tok == "" {
			return nil, errors.New("token 不能为空")
		}
		entry, err := findKubeEntry(input.File, input.User)
		if err != nil {
			return nil, err
		}
		backup, err := applyToken(entry, tok)
		if err != nil {
			return nil, err
		}
		verified := ""
		if !input.NoVerify {
			msg, err := verifyEntry(entry, tok)
			if err != nil {
				return nil, fmt.Errorf("已写入（备份：%s），但集群验证失败：%w", backup, err)
			}
			verified = msg
		}
		return map[string]any{
			"ok":          true,
			"backup":      backup,
			"tokenMasked": maskToken(tok),
			"verified":    verified,
		}, nil

	case "verify":
		if len(args) == 0 {
			return nil, errors.New("缺少参数")
		}
		var input struct {
			File string `json:"file"`
			User string `json:"user"`
		}
		if err := json.Unmarshal(args[0], &input); err != nil {
			return nil, errors.New("参数格式无效")
		}
		entry, err := findKubeEntry(input.File, input.User)
		if err != nil {
			return nil, err
		}
		if !entry.HasToken() {
			return nil, errors.New("该条目没有可验证的 token")
		}
		msg, err := verifyEntry(entry, entry.Token)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "message": msg}, nil

	case "doctor":
		cfg, err := loadVaultConfig()
		if err != nil || cfg == nil {
			return map[string]any{"ok": false, "message": "无法读取 Vault 配置"}, nil
		}
		start := time.Now()
		res, err := probeVault(cfg)
		if err != nil {
			return map[string]any{"ok": false, "message": err.Error()}, nil
		}
		return map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("Vault 可达（%s），耗时 %s。仅检查服务状态，未验证登录。", res, time.Since(start).Round(time.Millisecond)),
		}, nil

	case "logout":
		if err := clearVaultSession(); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil

	default:
		return nil, errors.New("不支持的方法: " + method)
	}
}
