package main

import (
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"
)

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
