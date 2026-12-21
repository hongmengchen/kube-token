package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"
)

func runDoctor() int {
	cfg, err := loadVaultConfig()
	if err != nil || cfg == nil {
		fmt.Fprintln(os.Stderr, "无法读取 Vault 配置，请在 TUI 中按 c 检查。")
		return 1
	}
	start := time.Now()
	result, err := probeVault(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("Vault 可达（%s），耗时 %s。登录等待上限 %s。\n", result, time.Since(start).Round(time.Millisecond), cfg.loginTimeout())
	fmt.Println("仅检查服务状态，未验证登录和令牌签发。")
	return 0
}

// The root health endpoint has its own status codes. No namespace, session,
// login body or redirects are needed for this check.
func probeVault(cfg *vaultConfig) (string, error) {
	if err := cfg.checkAddress(); err != nil {
		return "", err
	}
	client, err := newVaultHTTPClient(cfg)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()
	client.Timeout = 12 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequest(http.MethodGet, cfg.Addr+"/v1/sys/health", nil)
	if err != nil {
		return "", errors.New("Vault 地址无效")
	}
	status, data, err := sendVaultRequest(client, req, vaultHealth)
	if err != nil {
		return "", err
	}
	var h struct{ Initialized, Sealed, Standby *bool }
	if json.Unmarshal(data, &h) != nil || h.Initialized == nil || h.Sealed == nil || h.Standby == nil {
		return "", fmt.Errorf("收到 HTTP %d，但未取得 Vault 健康状态，请检查地址或网关。", status)
	}
	if !*h.Initialized || *h.Sealed {
		return "", errors.New("Vault 未初始化或已封存，请联系管理员。")
	}
	if *h.Standby && (status == 429 || status == 473 || status == 200) {
		return fmt.Sprintf("备用节点，HTTP %d", status), nil
	}
	if status != 200 {
		return "", fmt.Errorf("Vault 服务状态异常（HTTP %d），请联系管理员。", status)
	}
	return "活动节点，HTTP 200", nil
}
