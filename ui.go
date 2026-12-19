package main

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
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
