package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/hongmengchen/tui/theme"
)

type viewState int

const (
	viewList viewState = iota
	viewInput
	viewConfirm
	viewWorking
	viewResult
	viewPass
	viewConfig
	viewMessage
	viewKubectl
	viewKcInstall
)

var styles = theme.Default

type model struct {
	entries  []Entry
	scanErrs []error
	cursor   int
	state    viewState

	width, height int

	input    textinput.Model
	selected Entry
	backup   string
	result   string
	resultOK bool
	wrote    bool
	note     string

	// Vault
	cfg          *vaultConfig
	pass         textinput.Model
	fields       []textinput.Model
	focus        int
	source       string // token 来源：Vault / 手动
	workText     string
	vaultCtx     context.Context
	vaultCancel  context.CancelFunc
	vaultStarted time.Time
	message      string
	messageOK    bool
	vaultRetry   bool

	// 写入方式：kubectl / 内置
	kubectlPath string
	method      string

	// 一键安装官方 kubectl 的动画（和 upgrade 一致）
	kcBar       progress.Model
	kcCh        chan tea.Msg
	kcGen       int
	kcDir       string
	kcVersion   string
	kcPhase     kcPhase
	kcDone      int64
	kcTotal     int64
	kcSpeed     float64
	kcLastBytes int64
	kcLastTime  time.Time

	// 自身版本检查与升级
	latest    string
	checkErr  string
	updatedTo string

	// 自动更新：本机保存的 Vault 登录 + 到期前自动换 token
	session   *vaultSession
	autoBusy  bool
	autoApply bool

	spin spinner.Model
}

type applyDoneMsg struct {
	backup  string
	verify  string
	applied bool
	err     error
}

type vaultDoneMsg struct {
	ctx   context.Context
	login *vaultSession
	token string
	err   error
}

// autoRefreshDoneMsg 是免密换 token 的结果；token 拿到后直接写入，不经过确认页
type autoRefreshDoneMsg struct {
	entry Entry
	token string
	err   error
}

type autoTickMsg struct{}

type kubectlInstalledMsg struct {
	path string
	err  error
}

type kcPhase int

const (
	kcDownloading kcPhase = iota
	kcInstalling
)

// 带 gen：每次重新安装换一代，避免上一次残留的通道消息串进新的动画
type kubectlProgressMsg struct {
	gen         int
	done, total int64
}

type kubectlProgressClosedMsg struct{ gen int }

type kubectlVersionMsg struct {
	gen     int
	version string
}

type versionCheckMsg struct {
	latest string
	err    error
}

type selfUpdateDoneMsg struct {
	version string
	changed bool
	err     error
}

func newModel(entries []Entry, scanErrs []error) model {
	ti := textinput.New()
	ti.Placeholder = "粘贴 token"
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.Prompt = styles.Accent.Render("❯ ")
	ti.CharLimit = 4096

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = styles.Accent

	pw := textinput.New()
	pw.Placeholder = "Vault 密码"
	pw.EchoMode = textinput.EchoPassword
	pw.EchoCharacter = '•'
	pw.Prompt = styles.Accent.Render("❯ ")
	pw.CharLimit = 1024

	m := model{entries: entries, scanErrs: scanErrs, input: ti, spin: sp, pass: pw}
	if cfg, err := loadVaultConfig(); err != nil {
		m.note = "读取 Vault 配置失败: " + err.Error()
	} else {
		m.cfg = cfg
		m.session = loadVaultSession(cfg)
	}
	return m
}

func (m model) Init() tea.Cmd {
	if inDesk() {
		return nil
	}
	return tea.Batch(checkVersionCmd(), tea.Tick(2*time.Second, func(time.Time) tea.Msg {
		return autoTickMsg{}
	}))
}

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

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeKcBar()
		return m, nil

	case spinner.TickMsg:
		if m.state != viewWorking && m.state != viewKcInstall {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case versionCheckMsg:
		if msg.err != nil {
			m.checkErr = msg.err.Error()
		} else {
			m.latest = strings.TrimPrefix(msg.latest, "v")
		}
		return m, nil

	case selfUpdateDoneMsg:
		m.state = viewList
		if msg.err != nil {
			m.note = "更新失败: " + msg.err.Error()
			return m, nil
		}
		m.latest = msg.version
		if msg.changed {
			m.updatedTo = msg.version
			m.note = ""
		} else {
			m.note = "已经是最新版本"
		}
		return m, nil

	case autoTickMsg:
		if inDesk() {
			return m, nil
		}
		next := autoTickCmd()
		if m.state != viewList || m.autoBusy || m.cfg == nil || !m.cfg.AutoUpdate {
			return m, next
		}
		if e, ok := autoTargetEntry(m.entries, m.cfg); ok && autoDue(e, time.Now()) {
			updated, cmd := m.startAutoRefresh(e)
			return updated, tea.Batch(next, cmd)
		}
		return m, next

	case autoRefreshDoneMsg:
		m.autoBusy = false
		m.session = loadVaultSession(m.cfg)
		if msg.err != nil {
			m.state = viewList
			m.note = autoErrorNote(msg.err)
			return m, nil
		}
		m.selected = msg.entry
		m.autoApply = true
		m.autoBusy = true
		m.state = viewWorking
		m.workText = "正在写入并验证 " + msg.entry.User + " 的 token…"
		kp, ok := findKubectl()
		if !ok {
			kp = ""
		}
		return m, tea.Batch(m.spin.Tick, applyCmd(msg.entry, msg.token, kp))

	case kubectlVersionMsg:
		if msg.gen != m.kcGen {
			return m, nil
		}
		m.kcVersion = msg.version
		// 收到一条就要继续等下一帧，否则进度消息全堵在通道里
		return m, m.kcWaitProgress()

	case kubectlProgressMsg:
		m.kcDone, m.kcTotal = msg.done, msg.total
		now := time.Now()
		if d := now.Sub(m.kcLastTime).Seconds(); d >= 0.2 {
			m.kcSpeed = float64(m.kcDone-m.kcLastBytes) / d
			m.kcLastBytes, m.kcLastTime = m.kcDone, now
		}
		next := m.kcWaitProgress()
		if m.kcTotal > 0 {
			return m, tea.Batch(m.kcBar.SetPercent(float64(m.kcDone)/float64(m.kcTotal)), next)
		}
		return m, next

	case kubectlProgressClosedMsg:
		if msg.gen == m.kcGen && m.state == viewKcInstall {
			m.kcPhase = kcInstalling
		}
		return m, nil

	case progress.FrameMsg:
		if m.state != viewKcInstall {
			return m, nil
		}
		barModel, cmd := m.kcBar.Update(msg)
		if b, ok := barModel.(progress.Model); ok {
			m.kcBar = b
		}
		return m, cmd

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.endVaultRequest()
			return m, tea.Quit
		}
		return m.handleKey(msg)

	case kubectlInstalledMsg:
		if msg.err != nil {
			m.state = viewKubectl
			m.note = "安装失败: " + msg.err.Error()
			return m, nil
		}
		m.kubectlPath = msg.path
		m.method = "官方 kubectl"
		m.state = viewWorking
		m.workText = "正在写入并验证 token…"
		tok := strings.TrimSpace(m.input.Value())
		return m, tea.Batch(m.spin.Tick, applyCmd(m.selected, tok, msg.path))

	case vaultDoneMsg:
		cmd := m.vaultResult(msg)
		return m, cmd

	case applyDoneMsg:
		// 自动更新是后台行为：写完直接回列表，用一行提示说明结果，不弹结果页
		if m.autoApply {
			m.autoApply = false
			m.autoBusy = false
			m.state = viewList
			user := m.selected.User
			m.entries, m.scanErrs = scanEntries()
			m.clampCursor()
			switch {
			case msg.err == nil:
				m.note = "已自动更新 " + user + " 的 token"
				if msg.verify != "" {
					m.note += "（" + msg.verify + "）"
				}
			case msg.applied:
				m.note = "token 已自动写入，但验证失败：" + msg.err.Error()
			default:
				m.note = "自动更新失败：" + msg.err.Error()
			}
			return m, nil
		}
		m.state = viewResult
		m.backup = msg.backup
		m.wrote = msg.applied
		m.resultOK = msg.err == nil
		switch {
		case msg.err == nil:
			m.result = msg.verify
		case msg.applied:
			m.result = "token 已写入，但验证失败：" + msg.err.Error()
		default:
			m.result = msg.err.Error()
		}
		return m, nil
	}

	// 输入框还需要接收光标闪烁之类的消息
	switch m.state {
	case viewInput, viewConfirm:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	case viewPass:
		var cmd tea.Cmd
		m.pass, cmd = m.pass.Update(msg)
		return m, cmd
	case viewConfig:
		if len(m.fields) > 0 && m.focus < len(m.fields) {
			var cmd tea.Cmd
			m.fields[m.focus], cmd = m.fields[m.focus].Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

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

func applyCmd(e Entry, token, kubectlPath string) tea.Cmd {
	return func() tea.Msg {
		backup, err := applyTokenWith(e, token, kubectlPath)
		if err != nil {
			return applyDoneMsg{backup: backup, applied: backup != "", err: err}
		}
		verify, verr := verifyClusterWith(e.File, kubectlPath)
		if verr != nil {
			return applyDoneMsg{backup: backup, applied: true, err: verr}
		}
		return applyDoneMsg{backup: backup, applied: true, verify: verify}
	}
}

// ---------- 一键安装官方 kubectl（动画和 upgrade 一致） ----------

func (m *model) startKubectlInstall() (tea.Model, tea.Cmd) {
	m.kcBar = progress.New(progress.WithGradient("#6D28D9", "#A78BFA"), progress.WithoutPercentage())
	m.resizeKcBar()
	m.state = viewKcInstall
	m.kcPhase = kcDownloading
	m.kcVersion = ""
	m.kcDir = ""
	if d, err := kubectlInstallDir(); err == nil {
		m.kcDir = d
	}
	m.kcDone, m.kcTotal, m.kcSpeed, m.kcLastBytes = 0, 0, 0, 0
	m.kcLastTime = time.Now()
	m.kcGen++
	m.kcCh = make(chan tea.Msg, 128)
	return m, tea.Batch(m.spin.Tick, m.kcInstallCmd(), m.kcWaitProgress())
}

func (m *model) resizeKcBar() {
	w := m.width - 20
	if w > 44 {
		w = 44
	}
	if w < 12 {
		w = 12
	}
	m.kcBar.Width = w
}

func (m *model) kcInstallCmd() tea.Cmd {
	ch, gen := m.kcCh, m.kcGen
	return func() tea.Msg {
		defer close(ch)
		send := func(msg tea.Msg) {
			select {
			case ch <- msg:
			default: // 界面来不及消费就丢掉这帧，别把下载卡住
			}
		}
		path, err := installKubectlWith("", func(v string) {
			send(kubectlVersionMsg{gen: gen, version: v})
		}, func(done, total int64) {
			send(kubectlProgressMsg{gen: gen, done: done, total: total})
		})
		return kubectlInstalledMsg{path: path, err: err}
	}
}

func (m *model) kcWaitProgress() tea.Cmd {
	ch, gen := m.kcCh, m.kcGen
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return kubectlProgressClosedMsg{gen: gen}
		}
		return msg
	}
}

func (m *model) clampCursor() {
	if m.cursor >= len(m.entries) {
		m.cursor = len(m.entries) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// ---------- 渲染 ----------

func (m model) View() string {
	var body string
	switch m.state {
	case viewList, viewWorking:
		body = m.viewList()
	case viewInput:
		body = m.viewInput()
	case viewConfirm:
		body = m.viewConfirm()
	case viewResult:
		body = m.viewResult()
	case viewPass:
		body = m.viewPass()
	case viewConfig:
		body = m.viewConfig()
	case viewMessage:
		body = m.viewMessage()
	case viewKubectl:
		body = m.viewKubectl()
	case viewKcInstall:
		body = m.viewKcInstall()
	}
	return "\n" + body + "\n"
}

func (m model) viewList() string {
	var b strings.Builder
	stats := styles.Dim.Render("没有发现可用的 kubeconfig")
	if len(m.entries) > 0 {
		stats = styles.Dim.Render(fmt.Sprintf("%d 个 user · %d 个文件", len(m.entries), countFiles(m.entries)))
	}
	autoOn := styles.Dim.Render("[关]")
	if m.cfg != nil && m.cfg.AutoUpdate {
		autoOn = styles.Good.Render("[开]")
	}
	autoLine := styles.Key.Render("a") + styles.Dim.Render(" 自动更新 ") + autoOn +
		styles.Dim.Render("    "+m.sessionText())
	if inDesk() {
		autoLine = styles.Dim.Render("仅手动刷新    " + m.sessionText())
	}

	b.WriteString("\n")

	for i, e := range m.entries {
		b.WriteString(m.renderCard(e, i == m.cursor))
		b.WriteString("\n")
	}
	for _, err := range m.scanErrs {
		b.WriteString(styles.Warn.Render("  ! " + err.Error()))
		b.WriteString("\n")
	}

	if m.note != "" {
		b.WriteString("\n  " + styles.Accent.Render(m.note) + "\n")
	}

	b.WriteString("\n")
	hints := []string{"↑↓", "选择", "enter", "手动粘贴", "v", "从 Vault 获取", "c", "配置"}
	if !inDesk() {
		hints = append(hints, "a", "自动更新")
	}
	if m.canUpdate() {
		hints = append(hints, "U", "升级")
	}
	hints = append(hints, "q", exitHint())
	if m.state == viewWorking {
		b.WriteString(m.viewWorking())
	} else {
		b.WriteString(styles.Hints(hints...))
	}
	return brandHeader(m.width, m.height-lipgloss.Height(b.String())-5,
		styles.Title.Render("kube-token")+styles.Dim.Render("  v"+version+"  选择要更新的 user"),
		stats+m.updateStatus(),
		autoLine,
	) + b.String()
}

// updateStatus 显示当前版本之外的一小段状态：检查中 / 已是最新 / 可升级 / 已升级
func (m model) updateStatus() string {
	if inDesk() {
		return styles.Dim.Render("  ·  由 HD 管理版本")
	}
	switch {
	case m.updatedTo != "":
		return styles.Good.Render("  ·  已更新到 " + m.updatedTo + "，重开生效")
	case m.canUpdate():
		return styles.Warn.Render("  ·  最新 " + m.latest + "，按 U 升级")
	case m.latest != "":
		return styles.Dim.Render("  ·  已是最新")
	case m.checkErr != "":
		return styles.Dim.Render("  ·  检查更新失败")
	default:
		return styles.Dim.Render("  ·  检查更新中…")
	}
}

func (m model) renderCard(e Entry, selected bool) string {
	w := m.contentWidth()

	expLabel, _, expired := expiryLabel(e)
	exp := styles.Dim.Render(expLabel)
	if e.HasExp {
		if expired {
			exp = styles.Bad.Render(expLabel)
		} else {
			exp = styles.Good.Render(expLabel)
		}
	}

	// 不用 ◆ ● 这类 East-Asian ambiguous 宽度字符：lipgloss 按 1 格算、终端按 2 格渲染会折行
	tag := ""
	if e.IsCurrent {
		tag = styles.Accent.Render("当前 context")
	}
	fileAvail := w
	if tag != "" {
		fileAvail = w - lipgloss.Width(tag) - 1
	}
	fileShown := styles.Text.Render(theme.Truncate(shortenHome(e.File), fileAvail))
	gap := w - lipgloss.Width(fileShown) - lipgloss.Width(tag)
	if gap < 1 {
		gap = 1
	}
	fileLine := fileShown + strings.Repeat(" ", gap) + tag

	userLine := styles.Label.Render("user") + styles.Text.Render(theme.Truncate(e.User, w-10))

	tokenLine := styles.Label.Render("token")
	if e.HasToken() {
		tokenLine += styles.Dim.Render(maskToken(e.Token)) + styles.Dim.Render("  ·  ") + exp
	} else {
		tokenLine += styles.Warn.Render("(空)")
	}
	if e.HasExec {
		tokenLine += "  " + styles.Warn.Render("exec 自动续期")
	}

	body := fileLine + "\n" + userLine + "\n" + tokenLine
	if selected {
		return styles.CardOn.Render(body)
	}
	return styles.CardOff.Render(body)
}

func (m model) summary(e Entry) string {
	expLabel, _, expired := expiryLabel(e)
	exp := styles.Dim.Render(expLabel)
	if e.HasExp {
		if expired {
			exp = styles.Bad.Render(expLabel)
		} else {
			exp = styles.Good.Render(expLabel)
		}
	}
	lines := []string{
		styles.Label.Render("文件") + styles.Text.Render(shortenHome(e.File)),
		styles.Label.Render("user") + styles.Text.Render(theme.Truncate(e.User, m.contentWidth()-10)),
		styles.Label.Render("当前") + styles.Dim.Render(maskToken(e.Token)) + styles.Dim.Render("  ·  ") + exp,
	}
	return "  " + strings.Join(lines, "\n  ")
}

func (m model) viewInput() string {
	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + styles.Dim.Render("  粘贴新 token"))
	b.WriteString("\n\n")
	b.WriteString(m.summary(m.selected))
	b.WriteString("\n\n")
	b.WriteString("  " + styles.Dim.Render("新 token") + "\n")
	b.WriteString("  " + m.input.View() + "\n\n")
	if m.note != "" {
		b.WriteString("  " + styles.Accent.Render(m.note) + "\n\n")
	} else {
		b.WriteString("  " + styles.Dim.Render("粘贴后回车；也可以按 ctrl+y 从剪贴板读取") + "\n\n")
	}
	b.WriteString(styles.Hints("enter", "下一步", "ctrl+y", "读剪贴板", "esc", "返回"))
	return b.String()
}

func (m model) viewConfirm() string {
	e := m.selected
	tok := strings.TrimSpace(m.input.Value())

	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + styles.Dim.Render("  确认替换"))
	b.WriteString("\n\n")
	b.WriteString("  " + styles.Label.Render("文件") + styles.Text.Render(shortenHome(e.File)) + "\n")
	b.WriteString("  " + styles.Label.Render("user") + styles.Text.Render(theme.Truncate(e.User, m.contentWidth()-10)) + "\n")
	b.WriteString("  " + styles.Label.Render("旧") + styles.Dim.Render(maskToken(e.Token)) + "\n")
	b.WriteString("  " + styles.Label.Render("新") + styles.Accent.Render(maskToken(tok)) + "\n")
	if m.source != "" {
		b.WriteString("  " + styles.Label.Render("来源") + styles.Dim.Render(m.source) + "\n")
	}
	b.WriteString("\n")
	b.WriteString("  " + styles.Dim.Render("会先备份成 "+shortenHome(e.File)+".bak.<时间戳>") + "\n")

	if e.HasExec {
		b.WriteString("\n  " + styles.Warn.Render("注意：该 user 使用 exec 插件自动续期，写死 token 可能与它冲突") + "\n")
	}
	b.WriteString("\n")
	b.WriteString(styles.Hints("enter", "应用", "esc", "返回"))
	return b.String()
}

func (m model) viewWorking() string {
	text := m.workText
	if text == "" {
		text = "正在处理…"
	}
	suffix := ""
	if m.vaultCancel != nil {
		suffix = fmt.Sprintf("  %s  ", time.Since(m.vaultStarted).Truncate(time.Second)) + styles.Hints("esc", "取消等待")
	}
	if m.width > 0 {
		text = theme.Truncate(text, max(12, m.width-lipgloss.Width(suffix)-6))
	}
	return "  " + m.spin.View() + "  " + styles.Dim.Render(text) + suffix
}

func (m model) viewPass() string {
	user := ""
	if m.cfg != nil {
		user = m.cfg.Auth.Username
	}
	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + styles.Dim.Render("  从 Vault 获取 token"))
	b.WriteString("\n\n")
	b.WriteString(m.summary(m.selected))
	b.WriteString("\n\n")
	if m.cfg != nil {
		b.WriteString("  " + styles.Label.Render("Vault") + styles.Dim.Render(m.cfg.Addr) + "\n")
		b.WriteString("  " + styles.Label.Render("登录") + styles.Text.Render(m.cfg.Auth.Method+" / "+user) + "\n")
		b.WriteString("  " + styles.Label.Render("密钥") + styles.Dim.Render(m.cfg.Secret.Path) + "\n\n")
	}
	b.WriteString("  " + styles.Dim.Render("密码") + "\n")
	b.WriteString("  " + m.pass.View() + "\n\n")
	if m.note != "" {
		b.WriteString("  " + styles.Warn.Render(m.note) + "\n\n")
	} else {
		b.WriteString("  " + styles.Dim.Render("密码只用于这次登录，不会保存；换到的 Vault 登录存本机（0600），之后免密") + "\n\n")
	}
	b.WriteString(styles.Hints("enter", "登录并获取", "esc", "返回"))
	return b.String()
}

func (m model) viewConfig() string {
	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + styles.Dim.Render("  配置（只保存在本机，不会上传）"))
	b.WriteString("\n\n")

	for i, f := range m.fields {
		label := fmt.Sprintf("%-10s", configLabels[i])
		style := styles.Dim.Render(label)
		value := f.View()
		if i == m.focus {
			style = styles.Accent.Render(label)
			value = styles.Accent.Render(f.View())
		}
		b.WriteString("  " + style + " " + value + "\n")
	}

	b.WriteString("\n  " + styles.Dim.Render("请求参数写成 k=v，多个用逗号分隔；留空的项使用默认值") + "\n")
	if m.note != "" {
		b.WriteString("  " + styles.Warn.Render(m.note) + "\n")
	}
	b.WriteString("\n")
	b.WriteString(styles.Hints("↑↓", "切换", "enter", "编辑", "ctrl+s", "保存", "esc", "取消"))
	return b.String()
}

func (m model) viewKubectl() string {
	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + "  " + styles.Warn.Render("没有找到 kubectl"))
	b.WriteString("\n\n")
	b.WriteString("  " + styles.Text.Render("用官方 kubectl 写入最稳妥，行为和命令行完全一致；") + "\n")
	b.WriteString("  " + styles.Text.Render("也可以不装，由本程序直接改 YAML（照样先备份，注释和其它字段保留）。") + "\n\n")
	if m.note != "" {
		b.WriteString("  " + styles.Bad.Render(m.note) + "\n\n")
	}
	b.WriteString(styles.Hints("enter", "一键安装官方 kubectl", "n", "不安装，用内置方式", "esc", "返回"))
	return b.String()
}

// viewKcInstall 和 `kube-token upgrade` 用同一套动画：spinner + 渐变进度条 + 大小/速度
func (m model) viewKcInstall() string {
	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + styles.Dim.Render("  安装官方 kubectl"))
	b.WriteString("\n\n")

	switch m.kcPhase {
	case kcInstalling:
		b.WriteString("  " + m.spin.View() + " " + styles.Text.Render("正在校验并安装…"))
		b.WriteString("\n\n  " + m.kcBar.View())
		b.WriteString("\n\n  " + styles.Dim.Render(m.kcProgressText()))
	default:
		title := "正在下载官方 kubectl"
		if m.kcVersion != "" {
			title += " " + m.kcVersion
		}
		b.WriteString("  " + m.spin.View() + " " + styles.Text.Render(title))
		if m.kcTotal > 0 {
			b.WriteString("\n\n  " + m.kcBar.View())
			b.WriteString("\n\n  " + styles.Dim.Render(m.kcProgressText()))
		} else {
			b.WriteString("\n\n  " + styles.Dim.Render("正在连接 dl.k8s.io…"))
		}
	}

	if m.kcDir != "" {
		b.WriteString("\n\n  " + styles.Dim.Render("装到 "+shortenHome(m.kcDir)))
	}
	return b.String()
}

func (m model) kcProgressText() string {
	mb := func(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }
	speed := ""
	if m.kcSpeed > 0 {
		speed = fmt.Sprintf("  %s/s", mb(int64(m.kcSpeed)))
	}
	if m.kcTotal > 0 {
		pct := 100 * float64(m.kcDone) / float64(m.kcTotal)
		return fmt.Sprintf("%5.1f%%  %s / %s%s", pct, mb(m.kcDone), mb(m.kcTotal), speed)
	}
	return mb(m.kcDone) + speed
}

func (m model) viewMessage() string {
	hints := styles.Hints("任意键", "返回")
	if m.vaultRetry {
		hints = styles.Hints("v", "重新获取", "esc", "返回")
	}
	head := styles.Bad.Render("✗ 操作失败")
	if m.messageOK {
		head = styles.Good.Render("✓ 完成")
	}
	return styles.Title.Render("kube-token") + "  " + head + "\n\n" +
		"  " + styles.Text.Width(max(12, m.width-4)).Render(m.message) + "\n\n" +
		hints
}

func (m model) viewResult() string {
	e := m.selected

	var head string
	switch {
	case m.resultOK:
		head = styles.Good.Render("✓ 已更新")
	case m.wrote:
		head = styles.Warn.Render("! 已写入，但验证未通过")
	default:
		head = styles.Bad.Render("✗ 替换失败")
	}

	var b strings.Builder
	b.WriteString(styles.Title.Render("kube-token") + "  " + head)
	b.WriteString("\n\n")
	b.WriteString("  " + styles.Label.Render("文件") + styles.Text.Render(shortenHome(e.File)) + "\n")
	b.WriteString("  " + styles.Label.Render("user") + styles.Text.Render(theme.Truncate(e.User, m.contentWidth()-10)) + "\n")
	if m.method != "" {
		b.WriteString("  " + styles.Label.Render("方式") + styles.Dim.Render(m.method) + "\n")
	}
	if m.backup != "" {
		b.WriteString("  " + styles.Label.Render("备份") + styles.Dim.Render(shortenHome(m.backup)) + "\n")
	}
	if m.result != "" {
		label := "验证"
		style := styles.Good
		switch {
		case !m.resultOK && m.wrote:
			label, style = "问题", styles.Warn
		case !m.resultOK:
			label, style = "错误", styles.Bad
		}
		b.WriteString("  " + styles.Label.Render(label) + style.Render(m.result) + "\n")
	}
	if !m.resultOK && m.wrote && m.backup != "" {
		b.WriteString("\n  " + styles.Dim.Render("回滚: cp "+shortenHome(m.backup)+" "+shortenHome(e.File)) + "\n")
	}
	b.WriteString("\n")
	b.WriteString(styles.Hints("任意键", "返回列表"))
	return b.String()
}

func (m model) contentWidth() int {
	w := m.width - 4
	if w < 40 {
		w = 40
	}
	if w > 110 {
		w = 110
	}
	return w
}

func countFiles(entries []Entry) int {
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.File] = true
	}
	return len(seen)
}

func shortenHome(p string) string {
	home, err := homeDir()
	if err != nil || home == "" {
		return p
	}
	if strings.HasPrefix(p, home+"/") || strings.HasPrefix(p, home+"\\") {
		return "~" + p[len(home):]
	}
	return p
}
