package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	svcapp "github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

var (
	accent = lipgloss.NewStyle().Foreground(lipgloss.Color("#58d3a5"))
	blue   = lipgloss.NewStyle().Foreground(lipgloss.Color("#6cb6ff"))
	amber  = lipgloss.NewStyle().Foreground(lipgloss.Color("#e8b45a"))
	red    = lipgloss.NewStyle().Foreground(lipgloss.Color("#f07178"))
	text   = lipgloss.NewStyle().Foreground(lipgloss.Color("#e9eef5"))
	muted  = lipgloss.NewStyle().Foreground(lipgloss.Color("#8f9caa"))
	faint  = lipgloss.NewStyle().Foreground(lipgloss.Color("#667381"))
	line   = lipgloss.NewStyle().Foreground(lipgloss.Color("#27323e"))
	box    = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("#263b32")).
		Padding(0, 1)
	boxWide = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("#263b32")).
		Padding(0, 1)
	activeTab = lipgloss.NewStyle().
			Background(lipgloss.Color("#78e0b8")).
			Foreground(lipgloss.Color("#07100c")).
			Bold(true).
			Padding(0, 1)
	tabStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#7b948a")).Padding(0, 1)
	chipDirect = lipgloss.NewStyle().Foreground(lipgloss.Color("#9ee7c8")).Background(lipgloss.Color("#14231d")).Padding(0, 1)
	chipProxy  = lipgloss.NewStyle().Foreground(lipgloss.Color("#a8cdf5")).Background(lipgloss.Color("#101d27")).Padding(0, 1)
	chipBlock  = lipgloss.NewStyle().Foreground(lipgloss.Color("#f2a4a8")).Background(lipgloss.Color("#241416")).Padding(0, 1)
	chipMixed  = lipgloss.NewStyle().Foreground(lipgloss.Color("#e8c98f")).Background(lipgloss.Color("#211b12")).Padding(0, 1)
)

var screens = []string{"总览", "节点", "规则", "数据源", "DNS", "桥接", "LAN", "诊断"}

type actionMsg struct {
	text string
	err  error
}

type logsMsg struct {
	text string
	err  error
}

type Model struct {
	svc         svcapp.Backend
	status      svcapp.ServiceStatus
	screen      int
	width       int
	height      int
	busy        bool
	message     string
	logs        string
	importing   bool
	importInput string
}

func Run() error {
	backend, err := svcapp.NewBackend()
	if err != nil {
		return err
	}
	defer backend.Close()
	model := &Model{svc: backend, width: 120, height: 36}
	model.status = model.svc.Status()
	_, err = tea.NewProgram(model, tea.WithAltScreen()).Run()
	return err
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case actionMsg:
		m.busy = false
		if msg.err != nil {
			m.message = msg.err.Error()
		} else {
			m.message = msg.text
			m.status = m.svc.Status()
		}
		return m, nil
	case logsMsg:
		m.busy = false
		if msg.err != nil {
			m.logs = "无法读取日志：" + msg.err.Error()
		} else if msg.text == "" {
			m.logs = "暂无 causeway.service 日志。"
		} else {
			m.logs = msg.text
		}
		return m, nil
	case tea.KeyMsg:
		if m.busy {
			return m, nil
		}
		if m.importing {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc":
				m.importing = false
				m.importInput = ""
				m.message = "已取消导入"
			case "enter":
				raw := strings.TrimSpace(m.importInput)
				m.importing = false
				m.importInput = ""
				if raw == "" {
					m.message = "导入链接为空"
					break
				}
				m.busy = true
				return m, func() tea.Msg {
					view, err := m.svc.ImportNode(raw)
					if err != nil {
						return actionMsg{err: err}
					}
					return actionMsg{text: "已导入并加入节点库: " + firstNonEmpty(view.Name, view.Server)}
				}
			case "backspace", "ctrl+h":
				runes := []rune(m.importInput)
				if len(runes) > 0 {
					m.importInput = string(runes[:len(runes)-1])
				}
			case " ", "space":
				m.importInput += " "
			default:
				if msg.Type == tea.KeyRunes {
					m.importInput += string(msg.Runes)
				}
			}
			return m, nil
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "1", "2", "3", "4", "5", "6":
			m.screen = int(msg.String()[0] - '1')
		case "7":
			m.screen = 6
		case "8":
			m.screen = 7
			m.busy = true
			m.logs = "正在读取 causeway.service 日志…"
			return m, func() tea.Msg {
				text, err := m.svc.Logs(80)
				return logsMsg{text: text, err: err}
			}
		case "r":
			m.status = m.svc.Status()
			m.message = "已刷新"
		case "t":
			m.busy = true
			return m, func() tea.Msg {
				result, err := m.svc.TestNode()
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: fmt.Sprintf("引擎 %s · 检查 %v", result.Engine, result.OK)}
			}
		case "a":
			m.busy = true
			return m, func() tea.Msg {
				result, err := m.svc.Apply()
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: result.Message}
			}
		case "u":
			m.busy = true
			return m, func() tea.Msg {
				message, err := m.svc.RefreshSources()
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: message}
			}
		case "i":
			if m.screen != 1 {
				break
			}
			m.importing = true
			m.importInput = ""
			m.message = "粘贴节点链接，Enter 导入，Esc 取消"
		case "e":
			if m.screen != 6 {
				break
			}
			cfg := core.DefaultLANGatewayConfig(m.status.DNS)
			cfg.Enabled = true
			cfg.Interfaces = m.status.LANGateway.Interfaces
			cfg.CIDRs = m.status.LANGateway.CIDRs
			cfg.NAT = m.status.LANGateway.NAT
			cfg.FailMode = m.status.LANGateway.FailMode
			cfg.DNS.Endpoint = m.status.DNS.DNSAddress
			cfg.DNS.Port = 53
			m.busy = true
			return m, func() tea.Msg {
				if err := m.svc.SaveLANGateway(cfg); err != nil {
					return actionMsg{err: err}
				}
				result, err := m.svc.Apply()
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: "LAN 网关已启用 · " + result.Message}
			}
		case "d":
			if m.screen != 6 {
				break
			}
			cfg := core.DefaultLANGatewayConfig(m.status.DNS)
			cfg.Enabled = false
			cfg.Interfaces = m.status.LANGateway.Interfaces
			cfg.CIDRs = m.status.LANGateway.CIDRs
			cfg.NAT = m.status.LANGateway.NAT
			cfg.FailMode = m.status.LANGateway.FailMode
			cfg.DNS.Endpoint = m.status.DNS.DNSAddress
			cfg.DNS.Port = 53
			m.busy = true
			return m, func() tea.Msg {
				if err := m.svc.SaveLANGateway(cfg); err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: "LAN 网关已关闭，LAN 回直连"}
			}
		case "n":
			if m.screen != 1 {
				break
			}
			if len(m.status.Nodes) < 2 {
				m.message = "没有其他已保存节点"
				break
			}
			next := m.status.Nodes[0]
			for index, node := range m.status.Nodes {
				if node.Active {
					next = m.status.Nodes[(index+1)%len(m.status.Nodes)]
					break
				}
			}
			m.busy = true
			return m, func() tea.Msg {
				view, err := m.svc.ActivateNode(next.Name)
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: "已切换节点: " + firstNonEmpty(view.Name, view.Server) + " · 按 a 应用"}
			}
		case "m":
			current := m.status.Split.Mode
			next := core.ModeSmart
			for i, mode := range core.SplitModes {
				if mode == current {
					next = core.SplitModes[(i+1)%len(core.SplitModes)]
					break
				}
			}
			split := m.status.Split
			split.Mode = next
			if err := m.svc.SaveSplit(split); err != nil {
				m.message = err.Error()
			} else {
				m.status = m.svc.Status()
				m.message = "分流模式已保存：" + next.Label()
			}
		}
	}
	return m, nil
}

func (m *Model) View() string {
	width := m.width
	if width < 60 {
		width = 60
	}
	parts := []string{m.header(width), m.nav(width), m.body(width)}
	if m.importing {
		parts = append(parts, amber.Render("  导入节点> ")+m.importInput+accent.Render("▏"))
	} else if m.message != "" {
		parts = append(parts, amber.Render("  "+m.message))
	}
	content := strings.Join(parts, "\n")
	if m.height > 0 {
		lines := strings.Count(content, "\n") + 1
		target := m.height - 1
		if target > lines {
			content += strings.Repeat("\n", target-lines)
		}
	}
	return content + "\n" + m.keybar(width)
}

func (m *Model) header(width int) string {
	versionText := ""
	if m.status.Version != "" {
		versionText = "  v" + m.status.Version
		if m.status.Build != "" {
			versionText += " · " + m.status.Build
		}
	}
	left := accent.Bold(true).Render("CAUSEWAY") + faint.Render("  │  ") + text.Render("网络通路控制台") + faint.Render(versionText)
	right := muted.Render("引擎 " + firstNonEmpty(m.status.Engine, "—") + "  ·  " + m.status.NetworkMode.Label() + "  ·  " + fmt.Sprintf("%dx%d", m.width, m.height))
	gap := width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if gap < 1 {
		gap = 1
	}
	return " " + left + strings.Repeat(" ", gap) + right + " "
}

func (m *Model) nav(width int) string {
	var parts []string
	for i, screen := range screens {
		label := fmt.Sprintf("%d %s", i+1, screen)
		if i == m.screen {
			parts = append(parts, activeTab.Render(label))
		} else {
			parts = append(parts, tabStyle.Render(label))
		}
	}
	nav := " " + strings.Join(parts, " ")
	if m.busy {
		nav += muted.Render("  …")
	}
	return nav
}

func (m *Model) body(width int) string {
	narrow := width < 100
	contentWidth := width - 4
	switch m.screen {
	case 1:
		return m.nodeScreen(contentWidth, narrow)
	case 2:
		return m.rulesScreen(contentWidth, narrow)
	case 3:
		return m.dataScreen(contentWidth, narrow)
	case 4:
		return m.dnsScreen(contentWidth, narrow)
	case 5:
		return m.bridgeScreen(contentWidth, narrow)
	case 6:
		return m.lanScreen(contentWidth, narrow)
	case 7:
		return m.diagScreen(contentWidth, narrow)
	default:
		return m.overviewScreen(contentWidth, narrow)
	}
}

func (m *Model) overviewScreen(width int, narrow bool) string {
	left := text.Bold(true).Render("服务") + "\n" +
		serviceLine("causeway.service", m.serviceState("causeway.service")) + "\n" +
		serviceLine("causewayd.service", m.serviceState("causewayd.service")) + "\n" +
		muted.Render("本地端口 2080 · TUN 172.19.0.1") + "\n\n" +
		text.Bold(true).Render("规则") + "\n" +
		fmt.Sprintf("代理 %d · 直连 %d · 拦截 %d\n", m.status.Split.Policy.Count(core.ActionProxy), m.status.Split.Policy.Count(core.ActionDirect), m.status.Split.Policy.Count(core.ActionBlock)) +
		muted.Render("模式 "+m.status.Split.Mode.Label()+" · 数据源 "+fmt.Sprintf("%d/%d", m.status.Sources.Ready(), m.status.Sources.Total()))
	right := text.Bold(true).Render("通路") + "\n" +
		"应用 → 本地代理 127.0.0.1:2080\n" +
		"     → 公司代理 " + upstreamString(m.status.Upstream) + "\n" +
		"     → 节点 " + firstNonEmpty(m.status.Node.Server, "未配置") + "\n\n" +
		text.Bold(true).Render("节点") + "\n" +
		muted.Render("传输 ") + firstNonEmpty(m.status.Node.Transport.Type, "tcp") + "  ·  " + firstNonEmpty(m.status.Node.TLS.ServerName, "SNI 自动") + "\n" +
		muted.Render("网络 ") + m.status.NetworkMode.Label()
	return renderPair(left, right, width, narrow)
}

func (m *Model) nodeScreen(width int, narrow bool) string {
	node := m.status.Node
	left := text.Bold(true).Render("节点") + "\n" +
		"协议     " + firstNonEmpty(node.Protocol, "trojan") + "\n" +
		"服务器   " + firstNonEmpty(node.Server, "未配置") + "\n" +
		fmt.Sprintf("端口     %d\n", node.Port) +
		"传输     " + firstNonEmpty(node.Transport.Type, "tcp") + "\n" +
		"路径     " + firstNonEmpty(node.Transport.Path, "—") + "\n" +
		"TLS SNI  " + firstNonEmpty(node.TLS.ServerName, "自动") + "\n" +
		"密码     " + node.Password + "\n\n" +
		muted.Render("t 测试  a 保存并应用")
	saved := text.Bold(true).Render(fmt.Sprintf("已保存节点 · %d", len(m.status.Nodes))) + "\n"
	for index, savedNode := range m.status.Nodes {
		if index >= 6 {
			saved += muted.Render("…") + "\n"
			break
		}
		marker := "  "
		if savedNode.Active {
			marker = accent.Render("● ")
		}
		saved += marker + firstNonEmpty(savedNode.Name, savedNode.Server) + muted.Render(" · "+savedNode.Protocol) + "\n"
	}
	saved += "\n" + muted.Render("i 导入  n 切换  t 测试  a 应用")
	right := text.Bold(true).Render("上游出口") + "\n" +
		"模式     " + m.status.Upstream.Mode + "\n" +
		"代理     " + upstreamString(m.status.Upstream) + "\n" +
		"探测     " + firstNonEmpty(m.status.Upstream.ProbeURL, "—") + "\n\n" + saved
	return renderPair(left, right, width, narrow)
}

func (m *Model) rulesScreen(width int, narrow bool) string {
	var modes []string
	for _, mode := range core.SplitModes {
		label := mode.Label()
		if mode == m.status.Split.Mode {
			modes = append(modes, activeTab.Render(label))
		} else {
			modes = append(modes, tabStyle.Render(label))
		}
	}
	flow := text.Bold(true).Render("执行流程 · "+m.status.Split.Mode.Label()) + "\n" +
		flowLine("直连", "系统规则", "私有 / 回环 / 上游", "FIXED", "direct") + "\n" +
		flowLine("拦截", "广告拦截", "adlist + category-ads-all", "DROP", "block") + "\n" +
		flowLine("混合", "用户定义", fmt.Sprintf("%d 条用户规则", m.status.Split.Policy.Count(core.ActionProxy)+m.status.Split.Policy.Count(core.ActionDirect)+m.status.Split.Policy.Count(core.ActionBlock)), "编辑", "mixed") + "\n" +
		flowLine("代理", "模式系统规则", "gfwlist / chnlist / Geo", "FIXED", "proxy") + "\n" +
		flowLine("直连", "未命中流量", "按模式兜底", "FINAL", "direct")
	right := text.Bold(true).Render("数据源") + "\n" +
		fmt.Sprintf("%d/%d 就绪 · 更新 %s\n", m.status.Sources.Ready(), m.status.Sources.Total(), firstNonEmpty(m.status.Sources.UpdateTime, "04:00")) +
		muted.Render("chnroute · chnlist · gfwlist · Geo · adlist") + "\n\n" +
		text.Bold(true).Render("快捷键") + "\n" +
		muted.Render("m 切换模式  a 应用  r 刷新")
	modeLine := strings.Join(modes, " ")
	return box.Width(width).Render(modeLine) + "\n" + renderPair(flow, right, width, narrow)
}

func (m *Model) dataScreen(width int, narrow bool) string {
	var rows []string
	for _, source := range m.status.Sources.Sources {
		rows = append(rows, fmt.Sprintf("%-26s %-8s %-12s %s", source.Name, source.Format, humanSize(source.Size), core.SourceStatusLabel(source.Status)))
	}
	content := text.Bold(true).Render("下载状态 · "+fmt.Sprintf("%d/%d 就绪", m.status.Sources.Ready(), m.status.Sources.Total())) + "\n" +
		strings.Join(rows, "\n")
	right := text.Bold(true).Render("更新计划") + "\n" +
		"周期  周一 至 周日\n时间  " + firstNonEmpty(m.status.Sources.UpdateTime, "04:00") + "\n" +
		"调度  causewayd 内置\n\n" +
		muted.Render("u 更新  s 保存  r 刷新")
	if narrow {
		return box.Width(width).Render(content + "\n" + right)
	}
	return renderPair(content, right, width, false)
}

func (m *Model) dnsScreen(width int, narrow bool) string {
	dns := m.status.DNS
	left := text.Bold(true).Render("解析路径") + "\n" +
		"应用 → TUN :53 → DNS 分流\n" +
		"  ├─ 私有 / 内网 → 原 DNS\n" +
		"  ├─ 中国域名 → 国内 DNS\n" +
		"  ├─ 广告域名 → reject DROP\n" +
		"  └─ 海外 / 默认 → DoH → 节点\n\n" +
		muted.Render("TUN "+dns.TUNAddress+" · dns_mode "+dns.Mode)
	right := text.Bold(true).Render("系统 DNS") + "\n" +
		"平台   " + m.status.Platform + "\n" +
		"当前   " + dns.DNSAddress + " · TUN\n" +
		"严格路由 " + map[bool]string{true: "on", false: "off"}[dns.StrictRoute] + "\n" +
		"失败关闭 " + map[bool]string{true: "on", false: "off"}[dns.FailClosed]
	return renderPair(left, right, width, narrow)
}

func (m *Model) bridgeScreen(width int, narrow bool) string {
	current := m.status.NetworkMode
	policy := m.status.Bridge.Policies[current]
	left := text.Bold(true).Render("当前模式") + "\n" +
		accent.Bold(true).Render(strings.ToUpper(string(current))) + "  " + current.Label() + faint.Render(" · 当前") + "\n\n" +
		"出口     " + string(policy.Exit) + "\n" +
		"DNS      " + string(policy.DNS) + "\n" +
		"未命中   " + string(policy.Unmatched) + "\n" +
		"门户     " + map[bool]string{true: "开启", false: "关闭"}[policy.Portal] + "\n" +
		muted.Render("其他模式：家庭 · 酒店 · 未知")
	right := text.Bold(true).Render("上游出口") + "\n" +
		"模式     " + m.status.Upstream.Mode + "\n" +
		"代理     " + upstreamString(m.status.Upstream) + "\n" +
		"协议     " + firstNonEmpty(m.status.Upstream.Type, "http") + "\n\n" +
		muted.Render("m 模式策略  u 上游出口")
	return renderPair(left, right, width, narrow)
}

func (m *Model) lanScreen(width int, narrow bool) string {
	lan := m.status.LANGateway
	state := "未启用"
	if lan.Enabled {
		state = "规则未生效"
		if lan.Healthy {
			state = "运行正常"
		}
	}
	left := text.Bold(true).Render("LAN 网关 · "+state) + "\n" +
		"接口     " + firstNonEmpty(strings.Join(lan.Interfaces, ","), "—") + "\n" +
		"CIDR     " + firstNonEmpty(strings.Join(lan.CIDRs, ","), "—") + "\n" +
		"TUN      " + firstNonEmpty(lan.TUN, "未找到") + "\n" +
		"DNS      " + firstNonEmpty(lan.DNSEndpoint, "—") + "\n" +
		"NAT      " + firstNonEmpty(lan.NAT, "external") + "\n" +
		"失败模式 " + firstNonEmpty(lan.FailMode, "open") + "\n" +
		"规则     " + map[bool]string{true: "已安装", false: "未安装"}[lan.RulesInstalled] + "\n"
	if lan.LastError != "" {
		left += red.Render(lan.LastError) + "\n"
	}
	right := text.Bold(true).Render("说明") + "\n" +
		"LAN 客户端经策略路由进入 TUN，" + "\n" +
		"复用节点、分流与 DNS 接管。" + "\n\n" +
		"DNS endpoint 只暴露给宿主转发器，" + "\n" +
		"不抢占 LAN 53 端口。" + "\n\n" +
		muted.Render("e 启用  d 关闭  r 刷新  a 应用")
	return renderPair(left, right, width, narrow)
}

func (m *Model) diagScreen(width int, narrow bool) string {
	var services []string
	for _, service := range m.status.Services {
		state := service.Active
		if state == "" {
			state = "unknown"
		}
		services = append(services, fmt.Sprintf("%-24s %-10s %s", service.Name, state, service.Enabled))
	}
	versionText := ""
	if m.status.Version != "" {
		versionText = "v" + m.status.Version
		if m.status.Build != "" {
			versionText += " · build " + m.status.Build
		}
	}
	left := text.Bold(true).Render("系统服务") + "\n" +
		strings.Join(services, "\n") + "\n\n" +
		muted.Render(versionText) + "\n" +
		muted.Render("配置 "+m.status.ConfigPath)
	logs := strings.TrimRight(m.logs, "\n")
	if logs == "" {
		logs = "按 7 读取 journalctl -u causeway.service"
	}
	right := text.Bold(true).Render("日志") + "\n" + faint.Render(truncateLines(logs, 14))
	return renderPair(left, right, width, narrow)
}

func (m *Model) keybar(width int) string {
	keys := " 1-8 切换  r 刷新  t 测试  a 应用  i 导入  n 节点  m 模式  q 退出 "
	if width < 90 {
		keys = " 1-8 切换  r 刷新  q 退出 "
	}
	return faint.Render(keys)
}

func (m *Model) serviceState(name string) string {
	for _, service := range m.status.Services {
		if service.Name == name {
			if service.OK {
				return "运行中"
			}
			if service.Active == "" {
				return "未安装"
			}
			return service.Active
		}
	}
	return "未安装"
}

func serviceLine(name, state string) string {
	return fmt.Sprintf("%s %-18s %s", accent.Render("●"), name, state)
}

func flowLine(action, name, detail, right, tone string) string {
	return chip(action, tone) + " " + fmt.Sprintf("%-11s %-28s %s", name, detail, faint.Render(right))
}

func chip(label, tone string) string {
	switch tone {
	case "direct":
		return chipDirect.Render(label)
	case "proxy":
		return chipProxy.Render(label)
	case "block":
		return chipBlock.Render(label)
	default:
		return chipMixed.Render(label)
	}
}

func upstreamString(up core.Upstream) string {
	if up.Host == "" || up.Port == 0 {
		return "直连"
	}
	return fmt.Sprintf("%s:%d", up.Host, up.Port)
}

func humanSize(value int64) string {
	if value <= 0 {
		return "—"
	}
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := int64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func renderPair(left, right string, width int, narrow bool) string {
	if narrow {
		return box.Width(width).Render(left + "\n" + right)
	}
	leftW := width/2 - 1
	rightW := width - leftW - 1
	return lipgloss.JoinHorizontal(lipgloss.Top,
		box.Width(leftW).Render(left),
		boxWide.Width(rightW).Render(right),
	)
}

func truncateLines(value string, max int) string {
	lines := strings.Split(value, "\n")
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return strings.Join(lines, "\n")
}
