package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// autoTickCmd 每分钟看一眼：开着自动更新、token 快过期就免密换一个
func autoTickCmd() tea.Cmd {
	return tea.Tick(time.Minute, func(time.Time) tea.Msg { return autoTickMsg{} })
}

// One cancellable operation spans login and issuance. A late result cannot
// complete a later operation, even when it targets the same user.
func (m *model) startVaultRequest(password string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.vaultCtx, m.vaultCancel = ctx, cancel
	m.vaultStarted = time.Now()
	m.state = viewWorking
	cfg := m.cfg
	if password == "" {
		m.workText = "正在用已有的 Vault 登录获取令牌"
		return tea.Batch(m.spin.Tick, func() tea.Msg {
			tok, err := vaultFetchTokenAuto(ctx, cfg)
			return vaultDoneMsg{ctx: ctx, token: tok, err: err}
		})
	}
	m.workText = fmt.Sprintf("正在登录 Vault（最长 %s）", cfg.loginTimeout())
	if cfg.Auth.Method == "token" {
		m.workText = "正在准备 Vault 令牌"
	}
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		if err := cfg.validate(); err != nil {
			return vaultDoneMsg{ctx: ctx, err: err}
		}
		session, err := vaultLoginSession(ctx, cfg, password)
		return vaultDoneMsg{ctx: ctx, login: &session, err: err}
	})
}

func (m *model) endVaultRequest() {
	if m.vaultCancel != nil {
		m.vaultCancel()
	}
	m.vaultCtx, m.vaultCancel = nil, nil
}

func (m *model) vaultResult(msg vaultDoneMsg) tea.Cmd {
	if msg.ctx == nil || m.vaultCtx != msg.ctx {
		return nil
	}
	if msg.err == nil && msg.login != nil {
		cfg, s := m.cfg, *msg.login
		if cfg.Auth.Method != "token" {
			_, _ = saveVaultSession(cfg, s)
			m.session = loadVaultSession(cfg)
		}
		m.vaultStarted = time.Now()
		m.workText = "正在向 Vault 获取 Kubernetes 令牌"
		return func() tea.Msg {
			tok, err := vaultFetchTokenWithSession(msg.ctx, cfg, s)
			return vaultDoneMsg{ctx: msg.ctx, token: tok, err: err}
		}
	}
	m.endVaultRequest()
	m.session = loadVaultSession(m.cfg)
	if msg.err != nil {
		m.showMessage(msg.err.Error(), false)
		m.vaultRetry = true
		return nil
	}
	m.input.SetValue(msg.token)
	m.input.CursorEnd()
	m.source = "Vault"
	m.state = viewConfirm
	return nil
}

func autoRefreshCmd(cfg *vaultConfig, e Entry) tea.Cmd {
	return func() tea.Msg {
		tok, err := vaultFetchTokenAuto(context.Background(), cfg)
		return autoRefreshDoneMsg{entry: e, token: tok, err: err}
	}
}

func checkVersionCmd() tea.Cmd {
	return func() tea.Msg {
		rel, err := fetchLatestRelease()
		if err != nil {
			return versionCheckMsg{err: err}
		}
		return versionCheckMsg{latest: rel.TagName}
	}
}

func (m model) canUpdate() bool {
	return !inDesk() && m.updatedTo == "" && m.latest != "" && isNewer(m.latest, version)
}

// selfUpdateCmd 下载并替换当前可执行文件；替换后要重开程序才会用上新版本
func selfUpdateCmd() tea.Cmd {
	return func() tea.Msg {
		rel, err := fetchLatestRelease()
		if err != nil {
			return selfUpdateDoneMsg{err: err}
		}
		latest := strings.TrimPrefix(rel.TagName, "v")
		if !isNewer(latest, version) {
			return selfUpdateDoneMsg{version: latest}
		}
		if _, err := applyRelease(rel); err != nil {
			return selfUpdateDoneMsg{err: err}
		}
		return selfUpdateDoneMsg{version: latest, changed: true}
	}
}
