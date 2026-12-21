package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/hongmengchen/tui/theme"
)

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
