package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// findVaultCLI 留成变量，测试里可以替换
var findVaultCLI = lookupVaultCLI

func lookupVaultCLI() string {
	if p, err := exec.LookPath("vault"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		candidates := []string{}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			candidates = append(candidates, filepath.Join(local, "Microsoft", "WinGet", "Links", "vault.exe"))
		}
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, "scoop", "shims", "vault.exe"))
		}
		candidates = append(candidates,
			`C:\ProgramData\chocolatey\bin\vault.exe`,
			`C:\Program Files\HashiCorp\Vault\vault.exe`,
		)
		for _, c := range candidates {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c
			}
		}
	}
	return ""
}

func runVaultCLI(ctx context.Context, cfg *vaultConfig, stdin, token string, args ...string) ([]byte, []byte, int, error) {
	exe := findVaultCLI()
	if exe == "" {
		return nil, nil, -1, errors.New("未找到官方 vault CLI")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	env := append(os.Environ(), "VAULT_TOKEN="+token)
	if token == "" {
		home, err := os.MkdirTemp("", "kube-token-vault-*")
		if err != nil {
			return nil, nil, -1, err
		}
		defer os.RemoveAll(home)
		env = append(env, "HOME="+home, "USERPROFILE="+home, "VAULT_CONFIG_PATH="+filepath.Join(home, ".vault"))
	}
	if cfg != nil {
		if cfg.Addr != "" {
			env = append(env, "VAULT_ADDR="+cfg.Addr)
		}
		if cfg.Namespace != "" {
			env = append(env, "VAULT_NAMESPACE="+cfg.Namespace)
		}
		if cfg.TLS.CACert != "" {
			env = append(env, "VAULT_CACERT="+expandHome(cfg.TLS.CACert))
		}
		if cfg.TLS.Insecure {
			env = append(env, "VAULT_SKIP_VERIFY=true")
		}
	}
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			return stdout.Bytes(), stderr.Bytes(), -1, err
		}
	}
	return stdout.Bytes(), stderr.Bytes(), code, nil
}

type vaultCLIHealth struct {
	OK          bool   `json:"ok"`
	Initialized bool   `json:"initialized"`
	Sealed      bool   `json:"sealed"`
	Standby     bool   `json:"standby"`
	Version     string `json:"version,omitempty"`
	Message     string `json:"message"`
}

func vaultStatusCLI(cfg *vaultConfig) vaultCLIHealth {
	if cfg == nil || strings.TrimSpace(cfg.Addr) == "" {
		return vaultCLIHealth{Message: "尚未配置 Vault 地址"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	out, stderr, code, err := runVaultCLI(ctx, cfg, "", "", "status", "-format=json")
	if err != nil {
		return vaultCLIHealth{Message: err.Error()}
	}
	var payload struct {
		Initialized bool   `json:"initialized"`
		Sealed      bool   `json:"sealed"`
		Standby     bool   `json:"standby"`
		Version     string `json:"version"`
	}
	if jerr := json.Unmarshal(out, &payload); jerr != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = fmt.Sprintf("vault status 失败（退出码 %d）", code)
		}
		return vaultCLIHealth{Message: msg}
	}
	elapsed := time.Since(start).Round(time.Millisecond)
	if !payload.Initialized {
		return vaultCLIHealth{Initialized: false, Sealed: payload.Sealed, Version: payload.Version, Message: "Vault 未初始化"}
	}
	if payload.Sealed {
		return vaultCLIHealth{Initialized: true, Sealed: true, Version: payload.Version, Message: "Vault 已封存（sealed）"}
	}
	state := "主节点"
	if payload.Standby {
		state = "备用节点"
	}
	return vaultCLIHealth{
		OK:          true,
		Initialized: true,
		Sealed:      false,
		Standby:     payload.Standby,
		Version:     payload.Version,
		Message:     fmt.Sprintf("Vault 可达（%s，v%s，耗时 %s）", state, payload.Version, elapsed),
	}
}

type vaultCLISession struct {
	LoggedIn    bool     `json:"loggedIn"`
	DisplayName string   `json:"displayName,omitempty"`
	Policies    []string `json:"policies,omitempty"`
	ExpireTime  string   `json:"expireTime,omitempty"`
	Renewable   bool     `json:"renewable,omitempty"`
	Error       string   `json:"error,omitempty"`
}

func vaultLookupCLI(cfg *vaultConfig) vaultCLISession {
	if cfg == nil || strings.TrimSpace(cfg.Addr) == "" {
		return vaultCLISession{}
	}
	session := loadVaultSession(cfg)
	if session == nil {
		return vaultCLISession{Error: "请为此 Vault 预设登录"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return vaultLookupWithToken(ctx, cfg, session.Token)
}

func vaultLookupWithToken(ctx context.Context, cfg *vaultConfig, token string) vaultCLISession {
	out, _, code, err := runVaultCLI(ctx, cfg, "", token, "token", "lookup", "-format=json")
	if err != nil {
		return vaultCLISession{Error: err.Error()}
	}
	if code != 0 {
		return vaultCLISession{Error: "当前未登录 Vault 或令牌已失效"}
	}
	var payload struct {
		Data struct {
			DisplayName string   `json:"display_name"`
			Policies    []string `json:"policies"`
			ExpireTime  string   `json:"expire_time"`
			Renewable   bool     `json:"renewable"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return vaultCLISession{Error: "解析 vault token lookup 响应失败"}
	}
	return vaultCLISession{
		LoggedIn:    true,
		DisplayName: payload.Data.DisplayName,
		Policies:    payload.Data.Policies,
		ExpireTime:  payload.Data.ExpireTime,
		Renewable:   payload.Data.Renewable,
	}
}

func vaultLoginCLI(cfg *vaultConfig, password string) (vaultCLISession, error) {
	if cfg == nil || strings.TrimSpace(cfg.Addr) == "" {
		return vaultCLISession{}, errors.New("请先配置 Vault 地址")
	}
	if strings.TrimSpace(password) == "" {
		return vaultCLISession{}, errors.New("密码或 token 不能为空")
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.loginTimeout())
	defer cancel()

	var clientToken string
	if strings.EqualFold(cfg.Auth.Method, "token") {
		clientToken = strings.TrimSpace(password)
	} else {
		if strings.TrimSpace(cfg.Auth.Username) == "" {
			return vaultCLISession{}, errors.New("请填写 Vault 用户名")
		}
		authPath := cfg.Auth.Path
		if authPath == "" {
			authPath = cfg.Auth.Method
		}
		if authPath == "" {
			authPath = "ldap"
		}
		loginPath := fmt.Sprintf("auth/%s/login/%s", strings.Trim(authPath, "/"), strings.TrimSpace(cfg.Auth.Username))
		// Pass password via stdin so it never appears in process args or shell history.
		out, _, code, err := runVaultCLI(ctx, cfg, password, "", "write", "-format=json", loginPath, "password=-")
		if err != nil {
			return vaultCLISession{}, err
		}
		if code != 0 {
			return vaultCLISession{}, fmt.Errorf("Vault 登录失败（退出码 %d）", code)
		}
		var payload struct {
			Auth struct {
				ClientToken string `json:"client_token"`
			} `json:"auth"`
		}
		if err := json.Unmarshal(out, &payload); err != nil || strings.TrimSpace(payload.Auth.ClientToken) == "" {
			return vaultCLISession{}, errors.New("登录成功但未返回 client_token")
		}
		clientToken = strings.TrimSpace(payload.Auth.ClientToken)
	}

	// Bind the session to its Vault address and identity before allowing a preset switch.
	details := vaultLookupWithToken(ctx, cfg, clientToken)
	if !details.LoggedIn {
		return vaultCLISession{}, errors.New(details.Error)
	}
	expires, _ := time.Parse(time.RFC3339, details.ExpireTime)
	_, err := saveVaultSession(cfg, vaultSession{Token: clientToken, ExpiresAt: expires, Renewable: details.Renewable})
	return details, err
}

func vaultFetchTokenCLI(cfg *vaultConfig) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return vaultFetchTokenCLIContext(ctx, cfg)
}

func vaultFetchTokenCLIContext(ctx context.Context, cfg *vaultConfig) (string, error) {
	if cfg == nil || strings.TrimSpace(cfg.Addr) == "" {
		return "", errors.New("请先配置 Vault 地址")
	}
	if strings.TrimSpace(cfg.Secret.Path) == "" {
		return "", errors.New("请先配置 Vault 密钥路径（secret.path）")
	}
	ck := loadVaultSession(cfg)
	if ck == nil {
		return "", errNoVaultSession
	}
	var args []string
	if len(cfg.Secret.Params) > 0 {
		args = append(args, "write", "-format=json", cfg.Secret.Path)
		for k, v := range cfg.Secret.Params {
			args = append(args, k+"="+v)
		}
	} else {
		args = append(args, "read", "-format=json", cfg.Secret.Path)
	}
	out, _, code, err := runVaultCLI(ctx, cfg, "", ck.Token, args...)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("从 Vault 读取凭据失败（退出码 %d），请检查登录和权限", code)
	}
	var payload map[string]any
	if err := json.Unmarshal(out, &payload); err != nil {
		return "", errors.New("解析 Vault 响应失败")
	}
	return tokenFromVaultResponse(payload)
}
