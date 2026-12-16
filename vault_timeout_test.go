package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestVaultTimeoutConfig(t *testing.T) {
	isolateVaultConfig(t)
	cfg := testVaultConfig("https://vault.example.org")
	if cfg.loginTimeout() != 2*time.Minute {
		t.Fatal("LDAP login should tolerate slow directory lookups")
	}
	client, err := newVaultHTTPClient(cfg)
	if err != nil || client.Timeout != 30*time.Second {
		t.Fatal("unexpected timeout for other requests")
	}
	cfg.Auth.Method = "userpass"
	if cfg.loginTimeout() != 30*time.Second {
		t.Fatal("userpass changed")
	}
	cfg.LoginTimeout = 97 * time.Second
	m := model{cfg: cfg}
	m.openConfigForm()
	m.saveConfigFromForm()
	saved, err := loadVaultConfig()
	if err != nil || saved == nil || saved.loginTimeout() != 97*time.Second {
		t.Fatalf("lost timeout after config edit: %v", err)
	}
	cfg.LoginTimeout = -time.Second
	if cfg.validate() == nil {
		t.Fatal("negative timeout accepted")
	}
}

func TestSlowLoginDoesNotRetryOrExposeURL(t *testing.T) {
	isolateVaultConfig(t)
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	cfg := testVaultConfig(srv.URL)
	cfg.LoginTimeout = 300 * time.Millisecond
	_, err := vaultFetchToken(cfg, "dummy")
	if err == nil || !strings.Contains(err.Error(), "登录超时") || !strings.Contains(err.Error(), "等待响应") {
		t.Fatalf("unexpected timeout %v", err)
	}
	for _, hidden := range []string{"alice", "dummy", srv.URL, "/v1/"} {
		if strings.Contains(err.Error(), hidden) {
			t.Fatal("sensitive error details")
		}
	}
	if count.Load() != 1 || loadVaultSession(cfg) != nil {
		t.Fatal("retried or saved failed login")
	}
}

func TestCancelledLoginAndLateResponse(t *testing.T) {
	isolateVaultConfig(t)
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	cfg := testVaultConfig(srv.URL)
	m := newModel(nil, nil)
	m.cfg = cfg
	m.state = viewPass
	m.pass.SetValue("dummy")
	updated, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(model)
	if m.pass.Value() != "" || m.state != viewWorking || !strings.Contains(m.viewWorking(), "取消") {
		t.Fatal("bad pending state")
	}
	ctx := m.vaultCtx
	done := make(chan vaultDoneMsg, 1)
	login := cmd().(tea.BatchMsg)[1]
	go func() { done <- login().(vaultDoneMsg) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	updated, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(model)
	if m.state != viewList || ctx.Err() == nil {
		t.Fatal("Esc did not cancel")
	}
	select {
	case result := <-done:
		if !errors.Is(result.err, context.Canceled) {
			t.Fatalf("cancel: %v", result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("slow cancellation")
	}
	m.startVaultRequest("next")
	defer m.endVaultRequest()
	m.vaultResult(vaultDoneMsg{ctx: ctx, login: &vaultSession{Token: "late"}})
	m.vaultResult(vaultDoneMsg{ctx: ctx, token: "late"})
	if m.state != viewWorking || m.input.Value() != "" || loadVaultSession(cfg) != nil {
		t.Fatal("accepted stale result")
	}
}

func TestVaultOnlyConfirmsAfterIssuance(t *testing.T) {
	isolateVaultConfig(t)
	srv := fakeVault(t, "demo", "")
	defer srv.Close()
	m := newModel(nil, nil)
	m.cfg = testVaultConfig(srv.URL)
	login := m.startVaultRequest("demo")().(tea.BatchMsg)[1]
	issue := m.vaultResult(login().(vaultDoneMsg))
	if m.state != viewWorking || !strings.Contains(m.viewWorking(), "Kubernetes") {
		t.Fatal("missing issuance stage")
	}
	m.vaultResult(issue().(vaultDoneMsg))
	if m.state != viewConfirm || m.input.Value() == "" || m.vaultCancel != nil {
		t.Fatal("must reach confirmation")
	}
}

func TestVaultGatewayFailureIsNotAuthFailure(t *testing.T) {
	isolateVaultConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Vault 返回 403: sensitive upstream details", 504)
	}))
	defer srv.Close()
	cfg := testVaultConfig(srv.URL)
	if _, err := saveVaultSession(cfg, vaultSession{Token: "demo"}); err != nil {
		t.Fatal(err)
	}
	_, err := vaultFetchTokenAuto(t.Context(), cfg)
	if err == nil || !strings.Contains(err.Error(), "504") || strings.Contains(err.Error(), "sensitive") || loadVaultSession(cfg) == nil {
		t.Fatalf("gateway error: %v", err)
	}
}

func TestVaultDoctorDoesNotAuthenticate(t *testing.T) {
	isolateVaultConfig(t)
	t.Setenv("VAULT_TOKEN", "unused")
	for _, tt := range []struct {
		code int
		body string
		ok   bool
	}{
		{200, `{"initialized":true,"sealed":false,"standby":false}`, true},
		{429, `{"initialized":true,"sealed":false,"standby":true}`, true},
		{429, `{"errors":["rate limit"]}`, false}, {200, "<html>", false},
		{503, `{"initialized":true,"sealed":true,"standby":true}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v1/sys/health" || r.Header.Get("X-Vault-Token") != "" || r.Header.Get("X-Vault-Namespace") != "" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected health request")
			}
			w.WriteHeader(tt.code)
			fmt.Fprint(w, tt.body)
		}))
		cfg := testVaultConfig(srv.URL)
		cfg.Namespace = "private"
		_, err := probeVault(cfg)
		srv.Close()
		if (err == nil) != tt.ok {
			t.Errorf("status %d: %v", tt.code, err)
		}
	}
	path, _ := vaultSessionPath()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("session written by doctor")
	}
}
