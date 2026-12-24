package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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

func currentVaultConfig() *vaultConfig {
	cfg, err := loadVaultConfig()
	if err == nil && cfg != nil {
		return cfg
	}
	c := &vaultConfig{
		Addr: strings.TrimSpace(os.Getenv("VAULT_ADDR")),
		Auth: vaultAuth{Method: "ldap", Path: "ldap"},
	}
	normalizeVaultConfig(c)
	return c
}

// vaultConfigView 是给 GUI 的当前生效配置（不含任何密码或 token）
func vaultConfigView(cfg *vaultConfig) map[string]any {
	return map[string]any{
		"addr":         cfg.Addr,
		"namespace":    cfg.Namespace,
		"method":       cfg.Auth.Method,
		"path":         cfg.Auth.Path,
		"username":     cfg.Auth.Username,
		"secretPath":   cfg.Secret.Path,
		"secretParams": encodeParams(presetParams(cfg.Secret.Params)),
		"targetFile":   cfg.Target.File,
		"targetUser":   cfg.Target.User,
		"insecure":     cfg.TLS.Insecure,
		"caCert":       cfg.TLS.CACert,
		"autoUpdate":   cfg.AutoUpdate,
		"activePreset": cfg.ActivePreset,
	}
}

func handleHDMethod(method string, args []json.RawMessage) (any, error) {
	switch method {
	case "list":
		entries, scanErrs := scanEntries()
		now := time.Now()
		rows := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			expLabel, _, expired := expiryLabel(e)
			// soon：还没过期，但已进入自动刷新窗口（10 分钟）
			soon := e.HasExp && !expired && time.Until(e.Expiry) <= autoRefreshWindow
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
				"hasExpiry":   e.HasExp,
				"expiresAt":   unixMillis(e.Expiry),
				"soon":        soon,
				"expired":     expired,
				"autoDue":     autoDue(e, now),
			})
		}
		errStrings := make([]string, 0, len(scanErrs))
		for _, err := range scanErrs {
			errStrings = append(errStrings, err.Error())
		}
		return map[string]any{
			"version":           version,
			"entries":           rows,
			"errors":            errStrings,
			"autoWindowMinutes": int(autoRefreshWindow.Minutes()),
			"now":               now.UnixMilli(),
		}, nil

	case "autoRefreshStatus":
		return readAutoRefreshState()

	case "refreshSchedule":
		var action string
		if len(args) != 1 || json.Unmarshal(args[0], &action) != nil {
			return nil, errors.New("缺少定时任务操作")
		}
		installed, err := refreshSchedule(action)
		if err != nil {
			return nil, err
		}
		return map[string]any{"installed": installed}, nil

	case "vaultPresets":
		var raw json.RawMessage
		if len(args) > 0 {
			raw = args[0]
		}
		return handleVaultPresets(raw)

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

	case "vaultStatus":
		cliPath := findVaultCLI()
		cfg := currentVaultConfig()
		out := map[string]any{
			"cliFound":          cliPath != "",
			"cliPath":           cliPath,
			"config":            vaultConfigView(cfg),
			"presets":           presetsView(cfg)["presets"],
			"activePreset":      cfg.ActivePreset,
			"autoWindowMinutes": int(autoRefreshWindow.Minutes()),
		}
		if cliPath != "" && cfg.Addr != "" {
			out["health"] = vaultStatusCLI(cfg)
			out["session"] = vaultLookupCLI(cfg)
		} else if cfg.Addr != "" {
			start := time.Now()
			res, err := probeVault(cfg)
			if err != nil {
				out["health"] = vaultCLIHealth{Message: err.Error()}
			} else {
				out["health"] = vaultCLIHealth{OK: true, Initialized: true, Message: fmt.Sprintf("Vault 可达（%s，耗时 %s）", res, time.Since(start).Round(time.Millisecond))}
			}
			s := loadVaultSession(cfg)
			if s != nil {
				out["session"] = vaultCLISession{LoggedIn: true, DisplayName: cfg.Auth.Username, Renewable: s.Renewable}
			} else {
				out["session"] = vaultCLISession{Error: "未登录 Vault"}
			}
		} else {
			out["health"] = vaultCLIHealth{Message: "请先配置 Vault 地址"}
			out["session"] = vaultCLISession{}
		}
		return out, nil

	case "vaultConfig":
		if len(args) > 0 {
			var input struct {
				Addr         *string `json:"addr"`
				Namespace    *string `json:"namespace"`
				Method       *string `json:"method"`
				Path         *string `json:"path"`
				Username     *string `json:"username"`
				SecretPath   *string `json:"secretPath"`
				SecretParams *string `json:"secretParams"`
				TargetFile   *string `json:"targetFile"`
				TargetUser   *string `json:"targetUser"`
				Insecure     *bool   `json:"insecure"`
				CACert       *string `json:"caCert"`
				AutoUpdate   *bool   `json:"autoUpdate"`
			}
			if err := json.Unmarshal(args[0], &input); err != nil {
				return nil, errors.New("参数格式无效")
			}
			cfg := currentVaultConfig()
			if input.Addr != nil {
				cfg.Addr = strings.TrimSpace(*input.Addr)
			}
			if input.Namespace != nil {
				cfg.Namespace = strings.TrimSpace(*input.Namespace)
			}
			if input.Method != nil {
				cfg.Auth.Method = strings.TrimSpace(*input.Method)
			}
			if input.Path != nil {
				cfg.Auth.Path = strings.TrimSpace(*input.Path)
			}
			if input.Username != nil {
				cfg.Auth.Username = strings.TrimSpace(*input.Username)
			}
			if input.SecretPath != nil {
				cfg.Secret.Path = strings.TrimSpace(*input.SecretPath)
			}
			if input.SecretParams != nil {
				params := parseParams(*input.SecretParams)
				if len(params) != len(presetParams(params)) {
					return nil, errors.New("请求参数不能包含密码、令牌或密钥")
				}
				visibleParams := presetParams(cfg.Secret.Params)
				for key, value := range cfg.Secret.Params {
					if _, visible := visibleParams[key]; !visible {
						params[key] = value
					}
				}
				cfg.Secret.Params = params
			}
			if input.TargetFile != nil {
				cfg.Target.File = strings.TrimSpace(*input.TargetFile)
			}
			if input.TargetUser != nil {
				cfg.Target.User = strings.TrimSpace(*input.TargetUser)
			}
			if input.Insecure != nil {
				cfg.TLS.Insecure = *input.Insecure
			}
			if input.CACert != nil {
				cfg.TLS.CACert = strings.TrimSpace(*input.CACert)
			}
			if input.AutoUpdate != nil {
				cfg.AutoUpdate = *input.AutoUpdate
			}
			normalizeVaultConfig(cfg)
			if cfg.Addr != "" {
				if err := cfg.checkAddress(); err != nil {
					return nil, err
				}
			}
			syncActivePreset(cfg)
			if _, err := saveVaultConfig(cfg); err != nil {
				return nil, err
			}
		}
		return vaultConfigView(currentVaultConfig()), nil

	case "vaultLogin":
		if len(args) == 0 {
			return nil, errors.New("缺少参数")
		}
		var input struct {
			Password string `json:"password"`
		}
		if err := json.Unmarshal(args[0], &input); err != nil {
			return nil, errors.New("参数格式无效")
		}
		cfg := currentVaultConfig()
		if err := cfg.checkAddress(); err != nil {
			return nil, err
		}
		if findVaultCLI() != "" {
			sess, err := vaultLoginCLI(cfg, input.Password)
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "session": sess}, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), cfg.loginTimeout())
		defer cancel()
		s, err := vaultLoginSession(ctx, cfg, input.Password)
		if err != nil {
			return nil, err
		}
		if _, err := saveVaultSession(cfg, s); err != nil {
			return nil, err
		}
		return map[string]any{
			"ok":      true,
			"session": vaultCLISession{LoggedIn: true, DisplayName: cfg.Auth.Username, Renewable: s.Renewable},
		}, nil

	case "vaultRefresh":
		if len(args) == 0 {
			return nil, errors.New("缺少参数")
		}
		var input struct {
			File     string `json:"file"`
			User     string `json:"user"`
			NoVerify bool   `json:"noVerify"`
		}
		if err := json.Unmarshal(args[0], &input); err != nil {
			return nil, errors.New("参数格式无效")
		}
		cfg := currentVaultConfig()
		entry, err := findKubeEntry(input.File, input.User)
		if err != nil {
			return nil, err
		}
		var tok string
		if findVaultCLI() != "" {
			tok, err = vaultFetchTokenCLI(cfg)
		} else {
			s := loadVaultSession(cfg)
			if s == nil {
				return nil, errNoVaultSession
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			tok, err = vaultFetchTokenWithSession(ctx, cfg, *s)
		}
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
				return nil, fmt.Errorf("已从 Vault 获取并写入（备份：%s），但集群验证失败：%w", backup, err)
			}
			verified = msg
		}
		return map[string]any{
			"ok":          true,
			"backup":      backup,
			"tokenMasked": maskToken(tok),
			"verified":    verified,
		}, nil

	case "doctor":
		cfg := currentVaultConfig()
		if cfg.Addr == "" {
			return map[string]any{"ok": false, "message": "请先在 Vault 面板填写 Vault 地址"}, nil
		}
		if findVaultCLI() != "" {
			h := vaultStatusCLI(cfg)
			return map[string]any{"ok": h.OK, "message": h.Message}, nil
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
		return map[string]any{"ok": true, "loggedIn": loadVaultSession(currentVaultConfig()) != nil}, nil

	default:
		return nil, errors.New("不支持的方法: " + method)
	}
}
