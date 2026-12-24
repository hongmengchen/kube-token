package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

func (m model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.state {
	case viewList:
		switch k.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.entries)-1 {
				m.cursor++
			}
		case "enter":
			if len(m.entries) > 0 {
				m.selected = m.entries[m.cursor]
				m.input.SetValue("")
				m.input.Focus()
				m.note = ""
				m.state = viewInput
				return m, textinput.Blink
			}
		case "r":
			m.entries, m.scanErrs = scanEntries()
			m.clampCursor()
		case "v":
			return m.startVaultFlow()
		case "a":
			if inDesk() {
				m.note = "请在独立工具中管理自动换新"
				return m, nil
			}
			return m.toggleAuto()
		case "c":
			m.openConfigForm()
			m.state = viewConfig
			return m, textinput.Blink
		case "U":
			if m.canUpdate() {
				m.note = ""
				m.state = viewWorking
				m.workText = "正在更新到 " + m.latest + "…"
				return m, tea.Batch(m.spin.Tick, selfUpdateCmd())
			}
		case "q", "esc":
			return m, tea.Quit
		}

	case viewInput:
		switch k.String() {
		case "esc":
			m.input.Blur()
			m.state = viewList
			return m, nil
		case "ctrl+y":
			if s, err := readClipboard(); err != nil {
				m.note = err.Error()
			} else if s == "" {
				m.note = "剪贴板是空的"
			} else {
				m.input.SetValue(s)
				m.input.CursorEnd()
				m.note = fmt.Sprintf("已从剪贴板读取 %d 个字符", len(s))
			}
			return m, nil
		case "enter":
			tok := strings.TrimSpace(m.input.Value())
			if tok == "" {
				m.note = "token 不能为空"
				return m, nil
			}
			if strings.ContainsAny(tok, " \t\r\n") {
				m.note = "token 里含有空白字符，请检查粘贴内容"
				return m, nil
			}
			m.state = viewConfirm
			m.input.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		return m, cmd

	case viewConfirm:
		switch k.String() {
		case "esc":
			// 从 Vault 来的 token 回退时直接回列表，避免退回一个空输入框
			if m.source == "Vault" {
				m.source = ""
				m.state = viewList
				return m, nil
			}
			m.state = viewInput
			m.input.Focus()
			return m, textinput.Blink
		case "enter":
			tok := strings.TrimSpace(m.input.Value())
			if kp, ok := findKubectl(); ok {
				m.kubectlPath = kp
				m.method = "官方 kubectl"
				m.state = viewWorking
				m.workText = "正在写入并验证 token…"
				return m, tea.Batch(m.spin.Tick, applyCmd(m.selected, tok, kp))
			}
			// 没有 kubectl：先问要不要装官方版，再决定用哪种方式写
			m.state = viewKubectl
			m.note = ""
			return m, nil
		}

	case viewPass:
		switch k.String() {
		case "esc":
			m.pass.Blur()
			m.pass.Reset()
			m.source = ""
			m.state = viewList
			return m, nil
		case "enter":
			pw := m.pass.Value()
			if strings.TrimSpace(pw) == "" {
				m.note = "密码不能为空"
				return m, nil
			}
			m.pass.Blur()
			m.pass.Reset()
			cmd := m.startVaultRequest(pw)
			return m, cmd
		}
		var cmd tea.Cmd
		m.pass, cmd = m.pass.Update(k)
		return m, cmd

	case viewConfig:
		switch k.String() {
		case "esc":
			m.state = viewList
			m.note = "已取消"
			return m, nil
		case "up", "shift+tab":
			m.moveFocus(-1)
			return m, nil
		case "down", "tab":
			m.moveFocus(1)
			return m, nil
		case "ctrl+s":
			m.saveConfigFromForm()
			return m, nil
		}
		if len(m.fields) > 0 {
			var cmd tea.Cmd
			m.fields[m.focus], cmd = m.fields[m.focus].Update(k)
			return m, cmd
		}
		return m, nil

	case viewKubectl:
		switch k.String() {
		case "esc":
			m.state = viewConfirm
			return m, nil
		case "enter":
			return m.startKubectlInstall()
		case "n":
			m.kubectlPath = ""
			m.method = "内置（未装 kubectl）"
			m.state = viewWorking
			m.workText = "正在写入并验证 token…"
			tok := strings.TrimSpace(m.input.Value())
			return m, tea.Batch(m.spin.Tick, applyCmd(m.selected, tok, ""))
		}
		return m, nil

	case viewWorking:
		if k.String() == "esc" && m.vaultCancel != nil {
			m.endVaultRequest()
			m.state = viewList
			m.source = ""
			m.note = "已取消等待 Vault，未写入 kubeconfig"
			return m, nil
		}

	case viewMessage:
		if m.vaultRetry {
			m.vaultRetry = false
			m.source = ""
			if k.String() == "v" {
				return m.startVaultFlow()
			}
		}
		m.state = viewList
		return m, nil

	case viewResult:
		m.state = viewList
		m.source = ""
		m.entries, m.scanErrs = scanEntries()
		m.clampCursor()
		return m, nil
	}
	return m, nil
}

func (m *model) showMessage(text string, ok bool) {
	m.state = viewMessage
	m.vaultRetry = false
	m.message = text
	m.messageOK = ok
}

func (m *model) startVaultFlow() (tea.Model, tea.Cmd) {
	if len(m.entries) == 0 {
		m.showMessage("没有可用的 kubeconfig 条目", false)
		return m, nil
	}
	if m.cfg == nil {
		m.openConfigForm()
		m.state = viewConfig
		m.note = ""
		return m, textinput.Blink
	}

	entry := m.entries[m.cursor]
	if m.cfg.Target.User != "" || m.cfg.Target.File != "" {
		found, err := pickEntry(m.entries, m.cfg.Target.User, m.cfg.Target.File)
		if err != nil {
			m.showMessage(err.Error(), false)
			return m, nil
		}
		entry = found
	}

	m.selected = entry
	m.source = "Vault"
	m.pass.SetValue("")
	m.note = ""

	// 已经登录过 Vault（或设了 VAULT_TOKEN）：直接拿 token，不再问密码
	if os.Getenv("VAULT_TOKEN") != "" || m.session != nil {
		cmd := m.startVaultRequest("")
		return m, cmd
	}

	m.pass.Focus()
	m.state = viewPass
	return m, textinput.Blink
}

// startAutoRefresh 是后台自动更新：拿 token、写入、验证，全程不打断列表
func (m model) startAutoRefresh(e Entry) (tea.Model, tea.Cmd) {
	m.autoBusy = true
	m.state = viewWorking
	m.workText = "正在从 Vault 自动更新 " + e.User + " 的 token…"
	return m, tea.Batch(m.spin.Tick, autoRefreshCmd(m.cfg, e))
}

func autoErrorNote(err error) string {
	if errors.Is(err, errNoVaultSession) {
		return "自动更新待命：按 v 输入一次 Vault 密码，之后就不用再输"
	}
	return "自动更新失败：" + err.Error()
}

// toggleAuto 切换自动更新开关；打开时如果 token 已经该换了，立刻换一次
func (m model) toggleAuto() (tea.Model, tea.Cmd) {
	if m.cfg == nil {
		m.note = "先按 c 配置 Vault，再打开自动更新"
		return m, nil
	}
	m.cfg.AutoUpdate = !m.cfg.AutoUpdate
	if _, err := saveVaultConfig(m.cfg); err != nil {
		m.note = "开关没保存：" + err.Error()
		return m, nil
	}
	if !m.cfg.AutoUpdate {
		m.note = "自动更新已关闭"
		return m, nil
	}
	if m.session == nil && os.Getenv("VAULT_TOKEN") == "" {
		m.note = "自动更新已打开；先按 v 输入一次 Vault 密码，之后就不用再输"
		return m, nil
	}
	if e, ok := autoTargetEntry(m.entries, m.cfg); ok && autoDue(e, time.Now()) {
		return m.startAutoRefresh(e)
	}
	m.note = "自动更新已打开：token 到期前 10 分钟会自动换新"
	return m, nil
}

// sessionText 说明本机保存的 Vault 登录还能不能用
func (m model) sessionText() string {
	if m.cfg == nil {
		return "Vault 未配置"
	}
	if os.Getenv("VAULT_TOKEN") != "" {
		return "Vault 登录来自 VAULT_TOKEN"
	}
	s := m.session
	if s == nil {
		return "按 v 登录一次 Vault，之后免密"
	}
	if s.ExpiresAt.IsZero() {
		return "Vault 免密登录有效"
	}
	if d := time.Until(s.ExpiresAt); d > 0 {
		return "Vault 免密登录，剩 " + shortDur(d)
	}
	return "Vault 登录已过期，按 v 重输密码"
}

var configLabels = []string{
	"Vault 地址", "认证方式", "认证路径", "用户名",
	"密钥路径", "请求参数", "目标文件", "目标 user",
}

func (m *model) openConfigForm() {
	cfg := &vaultConfig{}
	if m.cfg != nil {
		*cfg = *m.cfg
	} else {
		cfg.Addr = os.Getenv("VAULT_ADDR")
		cfg.Auth.Method = "ldap"
		cfg.Auth.Path = "ldap"
		cfg.Auth.Username = os.Getenv("USER")
		if cfg.Auth.Username == "" {
			cfg.Auth.Username = os.Getenv("USERNAME")
		}
	}
	normalizeVaultConfig(cfg)

	values := []string{
		cfg.Addr, cfg.Auth.Method, cfg.Auth.Path, cfg.Auth.Username,
		cfg.Secret.Path, encodeParams(cfg.Secret.Params), cfg.Target.File, cfg.Target.User,
	}
	placeholders := []string{
		"https://vault.example.com", "ldap", "ldap", "你的用户名",
		"<mount>/creds/<role>", "<key>=<value>", "(留空=当前扫描到的文件)", "(留空=当前 context 的 user)",
	}

	m.fields = make([]textinput.Model, len(values))
	for i, v := range values {
		ti := textinput.New()
		ti.Prompt = ""
		ti.SetValue(v)
		ti.Placeholder = placeholders[i]
		ti.CharLimit = 1024
		m.fields[i] = ti
	}
	m.focus = 0
	m.fields[0].Focus()
	m.note = ""
}

func (m *model) moveFocus(delta int) {
	if len(m.fields) == 0 {
		return
	}
	m.fields[m.focus].Blur()
	m.focus = (m.focus + delta + len(m.fields)) % len(m.fields)
	m.fields[m.focus].Focus()
}

func (m *model) saveConfigFromForm() {
	if len(m.fields) < len(configLabels) {
		return
	}
	get := func(i int) string { return strings.TrimSpace(m.fields[i].Value()) }

	cfg := &vaultConfig{
		Addr: get(0),
		Auth: vaultAuth{Method: get(1), Path: get(2), Username: get(3)},
		Secret: vaultSecret{
			Path:   get(4),
			Params: parseParams(get(5)),
		},
		Target: vaultTarget{File: expandHome(get(6)), User: get(7)},
	}
	old := m.cfg
	if old != nil {
		cfg.Namespace = old.Namespace
		cfg.LoginTimeout = old.LoginTimeout
		cfg.TLS = old.TLS
		cfg.AutoUpdate = old.AutoUpdate
		inheritPresets(cfg, old)
	}
	normalizeVaultConfig(cfg)

	if err := cfg.validate(); err != nil {
		m.note = err.Error()
		return
	}
	path, err := saveVaultConfig(cfg)
	if err != nil {
		m.note = "保存失败: " + err.Error()
		return
	}
	// 地址或登录身份变了，旧的 Vault 登录不再适用
	if old == nil || old.Addr != cfg.Addr || old.Auth.Method != cfg.Auth.Method ||
		old.Auth.Path != cfg.Auth.Path || old.Auth.Username != cfg.Auth.Username {
		_ = clearVaultSession()
	}
	m.cfg = cfg
	m.session = loadVaultSession(cfg)
	m.state = viewList
	m.note = "已保存到 " + shortenHome(path) + "，按 v 获取 token"
}

// encodeParams / parseParams：把 map 在表单里表示成 k=v,k2=v2
func encodeParams(params map[string]string) string {
	var parts []string
	for k, v := range params {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func parseParams(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n'
	}) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			out[part] = ""
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}
