package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"gopkg.in/yaml.v3"
)

// vaultConfig 只存在本地（不随仓库分发），里面是公司内部的地址/路径/角色
type vaultConfig struct {
	Addr      string      `yaml:"addr"`
	Namespace string      `yaml:"namespace,omitempty"`
	Auth      vaultAuth   `yaml:"auth"`
	Secret    vaultSecret `yaml:"secret"`
	Target    vaultTarget `yaml:"target,omitempty"`
	TLS       vaultTLS    `yaml:"tls,omitempty"`
	// AutoUpdate 打开后，token 快过期时自动从 Vault 换新（TUI 里按 a 切换）
	AutoUpdate   bool          `yaml:"auto_update,omitempty"`
	LoginTimeout time.Duration `yaml:"login_timeout,omitempty"`
	// Presets 是命名的 Vault 配置预设（不含密码/token）；顶层字段仍是当前生效的配置，
	// ActivePreset 记录它来自哪个预设。
	Presets      []vaultPreset `yaml:"presets"`
	ActivePreset string        `yaml:"active_preset,omitempty"`
}

type vaultAuth struct {
	Method   string `yaml:"method"` // ldap / userpass / token
	Path     string `yaml:"path"`   // 认证挂载点，默认 ldap
	Username string `yaml:"username"`
}

type vaultSecret struct {
	Path   string            `yaml:"path"`
	Params map[string]string `yaml:"params,omitempty"`
}

type vaultTarget struct {
	File string `yaml:"file,omitempty"`
	User string `yaml:"user,omitempty"`
}

type vaultTLS struct {
	CACert   string `yaml:"ca_cert,omitempty"`
	Insecure bool   `yaml:"insecure,omitempty"`
}

// userConfigDir 留成变量，测试里可以指向临时目录
var userConfigDir = os.UserConfigDir

func vaultConfigPath() (string, error) {
	dir, err := userConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kube-token", "config.yaml"), nil
}

// loadVaultConfig 没有配置文件时返回 (nil, nil)
func loadVaultConfig() (*vaultConfig, error) {
	path, err := vaultConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cfg vaultConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	normalizeVaultConfig(&cfg)
	return &cfg, nil
}

func saveVaultConfig(cfg *vaultConfig) (string, error) {
	path, err := vaultConfigPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	normalizeVaultConfig(cfg)
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return "", err
	}
	// 先写临时文件再改名，后台刷新循环读配置时不会读到写了一半的文件
	if err := writeLocalState(path, data); err != nil {
		return "", err
	}
	_ = syncRefreshSchedule(false)
	return path, nil
}

func normalizeVaultConfig(cfg *vaultConfig) {
	cfg.Addr = strings.TrimRight(strings.TrimSpace(cfg.Addr), "/")
	if cfg.Auth.Method == "" {
		cfg.Auth.Method = "ldap"
	}
	if cfg.Auth.Path == "" {
		cfg.Auth.Path = cfg.Auth.Method
	}
	cfg.Secret.Path = strings.Trim(strings.TrimSpace(cfg.Secret.Path), "/")
	if cfg.Secret.Params == nil {
		cfg.Secret.Params = map[string]string{}
	}
	ensurePresets(cfg)
}

func (c *vaultConfig) validate() error {
	if c.Addr == "" {
		return errors.New("Vault 地址不能为空")
	}
	if err := c.checkAddress(); err != nil {
		return err
	}
	if c.LoginTimeout < 0 {
		return errors.New("login_timeout 需要正数时长，例如 2m")
	}
	if c.Auth.Username == "" && c.Auth.Method != "token" {
		return errors.New("用户名为空")
	}
	if c.Secret.Path == "" {
		return errors.New("密钥路径不能为空")
	}
	return nil
}

func (c *vaultConfig) checkAddress() error {
	u, err := url.Parse(c.Addr)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("请检查 Vault 地址，填写 http 或 https 服务地址")
	}
	return nil
}

const (
	vaultLogin  = "Vault 登录"
	vaultIssue  = "Vault 获取令牌"
	vaultRenew  = "Vault 续期"
	vaultHealth = "Vault 健康检查"
)

func (c *vaultConfig) loginTimeout() time.Duration {
	if c.LoginTimeout > 0 {
		return c.LoginTimeout
	}
	// LDAP may still be waiting for a directory response after 30 seconds.
	if strings.EqualFold(c.Auth.Method, "ldap") || c.Auth.Method == "" {
		return 2 * time.Minute
	}
	return 30 * time.Second
}

func newVaultHTTPClient(cfg *vaultConfig) (*http.Client, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.TLS.Insecure {
		tlsCfg.InsecureSkipVerify = true // 本地配置显式开启，用于自签证书
	}
	if cfg.TLS.CACert != "" {
		pem, err := os.ReadFile(expandHome(cfg.TLS.CACert))
		if err != nil {
			return nil, fmt.Errorf("读取 CA 证书失败: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("CA 证书解析失败")
		}
		tlsCfg.RootCAs = pool
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:     tlsCfg,
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
			Proxy:               http.ProxyFromEnvironment,
		},
	}, nil
}

// Only display the operation and stage. url.Error contains the login name and request URL.
func vaultTransportError(op, stage string, d time.Duration, err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	var n net.Error
	if errors.As(err, &n) && n.Timeout() {
		hint := "请检查网络、VPN 或代理设置。"
		if stage == "等待响应" || stage == "读取响应" {
			hint = "请稍后重试，持续超时请检查 Vault 服务状态。"
			if op == vaultLogin {
				hint = "若持续超时，请检查 Vault 与认证服务的连接。"
			}
		}
		return fmt.Errorf("%s超时（%s，%s）\n%s", op, stage, d, hint)
	}
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &dns):
		return fmt.Errorf("%s失败，无法解析服务地址。请检查 DNS 和 VPN。", op)
	case errors.As(err, &cert):
		return fmt.Errorf("%s失败，TLS 证书验证未通过。请检查服务地址和 CA 证书。", op)
	default:
		return fmt.Errorf("%s失败（%s）。请检查网络、VPN 和代理设置。", op, stage)
	}
}

type vaultHTTPError struct {
	op     string
	status int
	detail string
}

func (e *vaultHTTPError) Error() string {
	return fmt.Sprintf("%s失败（HTTP %d）%s", e.op, e.status, e.detail)
}

func vaultResponseError(op string, status int, body []byte) error {
	// Never echo an arbitrary gateway page, request path or secret from a failed response.
	var detail string
	switch status {
	case 401, 403:
		detail = "，请检查登录状态和权限。"
	case 404:
		detail = "，请检查 Vault 挂载点和请求路径。"
	case 429:
		detail = "，请稍后再试。"
	case 502, 503, 504:
		detail = "，网关或上游服务暂时不可用。"
	}
	var payload struct {
		Errors []string `json:"errors"`
	}
	if status == 400 || status == 403 {
		_ = json.Unmarshal(body, &payload)
		for _, msg := range payload.Errors {
			if op == vaultLogin && strings.EqualFold(msg, "invalid username or password") {
				detail = "，用户名或密码错误（invalid username or password）。"
			}
		}
	}
	return &vaultHTTPError{op, status, detail}
}

func (c *vaultConfig) request(ctx context.Context, op, path, token string, body any) (map[string]any, error) {
	client, err := newVaultHTTPClient(c)
	if err != nil {
		return nil, err
	}

	defer client.CloseIdleConnections()
	if op == vaultLogin {
		client.Timeout = c.loginTimeout()
	}
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(buf)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Addr+"/v1/"+strings.TrimLeft(path, "/"), reader)
	if err != nil {
		return nil, errors.New("Vault 请求地址无效，请检查配置")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Vault-Token", token)
	}
	if c.Namespace != "" {
		req.Header.Set("X-Vault-Namespace", c.Namespace)
	}

	status, data, err := sendVaultRequest(client, req, op)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, vaultResponseError(op, status, data)
	}
	var out map[string]any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("%s失败，未收到有效的 JSON 响应", op)
		}
	}
	return out, nil
}

// vaultLoginSession 用 LDAP/username-password 换 Vault client token；
// method=token 时直接把密码当 token
func vaultLoginSession(ctx context.Context, cfg *vaultConfig, password string) (vaultSession, error) {
	if cfg.Auth.Method == "token" {
		if strings.TrimSpace(password) == "" {
			return vaultSession{}, errors.New("Vault token 为空")
		}
		return vaultSession{Token: strings.TrimSpace(password)}, nil
	}

	path := fmt.Sprintf("auth/%s/login/%s", cfg.Auth.Path, url.PathEscape(cfg.Auth.Username))
	out, err := cfg.request(ctx, vaultLogin, path, "", map[string]string{"password": password})
	if err != nil {
		return vaultSession{}, err
	}
	auth, _ := out["auth"].(map[string]any)
	s := sessionFromAuth(auth)
	if s.Token == "" {
		return vaultSession{}, errors.New("登录成功但没拿到 client_token")
	}
	return s, nil
}

// vaultFetchTokenWithSession 用已有的 client token 读 creds 接口，取服务账号 token
func vaultFetchTokenWithSession(ctx context.Context, cfg *vaultConfig, s vaultSession) (string, error) {
	out, err := cfg.request(ctx, vaultIssue, cfg.Secret.Path, s.Token, cfg.Secret.Params)
	if err != nil {
		return "", err
	}
	return tokenFromVaultResponse(out)
}

func tokenFromVaultResponse(out map[string]any) (string, error) {
	data, _ := out["data"].(map[string]any)
	if data == nil {
		return "", errors.New("响应里没有 data")
	}
	// kubernetes secrets engine: service_account_token；KV: token / client_token
	keys := []string{"service_account_token", "token", "client_token"}
	if token, ok := firstString(data, keys); ok {
		return token, nil
	}
	if nested, ok := data["data"].(map[string]any); ok {
		if token, ok := firstString(nested, keys); ok {
			return token, nil
		}
	}
	var available []string
	for k := range data {
		available = append(available, k)
	}
	return "", fmt.Errorf("响应里没找到 token 字段（可用字段: %s）", strings.Join(available, ", "))
}

func firstString(m map[string]any, keys []string) (string, bool) {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func sendVaultRequest(client *http.Client, req *http.Request, op string) (int, []byte, error) {
	var phase atomic.Value
	phase.Store("建立连接")
	trace := &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { phase.Store("解析地址") },
		ConnectStart:      func(string, string) { phase.Store("连接服务") },
		TLSHandshakeStart: func() { phase.Store("TLS 握手") },
		GotConn:           func(httptrace.GotConnInfo) { phase.Store("发送请求") },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				phase.Store("等待响应")
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, vaultTransportError(op, phase.Load().(string), time.Since(start).Round(time.Millisecond), err)
	}
	defer resp.Body.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return 0, nil, vaultTransportError(op, "读取响应", time.Since(start).Round(time.Millisecond), err)
	}
	if len(data) > limit {
		return 0, nil, fmt.Errorf("%s失败，响应过大", op)
	}
	return resp.StatusCode, data, nil
}
