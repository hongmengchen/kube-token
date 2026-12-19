package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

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
