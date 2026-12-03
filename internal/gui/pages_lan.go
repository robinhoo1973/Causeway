package gui

import (
	"net"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageLAN() fyne.CanvasObject {
	status := ui.status.LANGateway
	healthyState := "未启用"
	healthColor := colorMuted
	if status.Enabled {
		healthyState = "规则未生效"
		healthColor = colorAmber
		if status.Healthy {
			healthyState = "运行正常"
			healthColor = colorAccent
		}
	}
	enabled := widget.NewCheck("启用 LAN 网关", nil)
	enabled.SetChecked(status.Enabled)
	interfaceOptions := append([]string(nil), status.AvailableInterfaces...)
	currentInterface := firstString(status.Interfaces)
	found := false
	for _, name := range interfaceOptions {
		if name == currentInterface {
			found = true
			break
		}
	}
	if !found {
		currentInterface = ""
	}
	interfaces := widget.NewSelect(interfaceOptions, nil)
	if currentInterface != "" {
		interfaces.SetSelected(currentInterface)
	} else if len(interfaceOptions) > 0 {
		interfaces.SetSelectedIndex(0)
	}
	cidrs := widget.NewEntry()
	cidrs.SetText(strings.Join(status.CIDRs, ","))
	cidrs.SetPlaceHolder("192.168.50.0/24")
	nat := widget.NewSelect([]string{"external", "auto", "none"}, nil)
	nat.SetSelected(firstNonEmpty(status.NAT, "external"))
	failMode := widget.NewSelect([]string{"open", "closed"}, nil)
	failMode.SetSelected(firstNonEmpty(status.FailMode, "open"))
	dnsEndpoint := widget.NewEntry()
	endpointHost := firstNonEmpty(status.DNSEndpoint, ui.status.DNS.DNSAddress)
	if host, _, err := net.SplitHostPort(endpointHost); err == nil {
		endpointHost = host
	}
	dnsEndpoint.SetText(endpointHost)
	dnsEndpoint.SetPlaceHolder("172.19.0.2")
	allowProxy := widget.NewCheck("允许 LAN 访问本地代理端口 2080（不建议）", nil)
	allowProxy.SetChecked(ui.ConfigLANGatewayAllowProxy())

	form := widget.NewForm(
		widget.NewFormItem("LAN 接口", interfaces),
		widget.NewFormItem("LAN CIDR", cidrs),
		widget.NewFormItem("NAT 模式", nat),
		widget.NewFormItem("失败模式", failMode),
		widget.NewFormItem("DNS endpoint", dnsEndpoint),
	)
	save := func() {
		cfg := core.DefaultLANGatewayConfig(ui.status.DNS)
		current := ui.status.LANGateway
		cfg.Enabled = enabled.Checked
		cfg.Interfaces = []string{interfaces.Selected}
		cfg.CIDRs = splitCSV(cidrs.Text)
		cfg.NAT = nat.Selected
		cfg.FailMode = failMode.Selected
		cfg.DNS.Mode = "external"
		cfg.DNS.Endpoint = strings.TrimSpace(dnsEndpoint.Text)
		cfg.DNS.Port = 53
		cfg.AllowProxyPort = allowProxy.Checked
		if !cfg.Enabled {
			if err := ui.svc.SaveLANGateway(cfg); err != nil {
				ui.err("保存 LAN 网关失败", err)
				return
			}
			ui.info("LAN 网关", "已关闭，LAN 流量恢复直连。")
			ui.refresh()
			return
		}
		if err := ui.svc.SaveLANGateway(cfg); err != nil {
			ui.err("保存 LAN 网关失败", err)
			return
		}
		result, err := ui.svc.Apply()
		if err != nil {
			ui.err("应用 LAN 网关失败", err)
			return
		}
		ui.info("LAN 网关已启用", result.Message+"\nDNS endpoint: "+current.DNSEndpoint)
		ui.refresh()
	}
	actions := container.NewHBox(
		button("保存并应用", widget.HighImportance, save),
		button("仅保存", widget.LowImportance, func() {
			cfg := core.DefaultLANGatewayConfig(ui.status.DNS)
			cfg.Enabled = enabled.Checked
			cfg.Interfaces = []string{interfaces.Selected}
			cfg.CIDRs = splitCSV(cidrs.Text)
			cfg.NAT = nat.Selected
			cfg.FailMode = failMode.Selected
			cfg.DNS.Endpoint = strings.TrimSpace(dnsEndpoint.Text)
			cfg.DNS.Port = 53
			cfg.AllowProxyPort = allowProxy.Checked
			if err := ui.svc.SaveLANGateway(cfg); err != nil {
				ui.err("保存 LAN 网关失败", err)
				return
			}
			ui.info("LAN 网关", "配置已保存；运行 Apply 后生效。")
			ui.refresh()
		}),
	)
	statusRows := [][]string{
		{"状态", healthyState},
		{"TUN", firstNonEmpty(status.TUN, "未找到")},
		{"DNS endpoint", firstNonEmpty(status.DNSEndpoint, "未配置")},
		{"规则", map[bool]string{true: "已安装", false: "未安装"}[status.RulesInstalled]},
		{"IP 转发", map[bool]string{true: "开启", false: "关闭"}[status.IPForward]},
	}
	if status.LastError != "" {
		statusRows = append(statusRows, []string{"错误", status.LastError})
	}
	statusPanel := panel("LAN 网关状态", container.NewVBox(
		container.NewHBox(statusDot(healthColor), heading(healthyState), chip(firstNonEmpty(status.FailMode, "open"), "mixed")),
		dataTable([]string{"字段", "值"}, statusRows),
	))
	formPanel := panel("LAN 网关配置", container.NewVBox(
		body("让 br-lan 等 LAN 接口的客户端透明使用 Causeway 的节点与分流。需要先启用 DNS 接管（TUN）。"),
		enabled,
		form,
		allowProxy,
		actions,
		muted("只列出有 IPv4、不是默认路由出口、非 TUN/VPN 的接口。"),
		muted("默认 fail-open：Causeway 停止时自动清理规则，LAN 回直连。NAT external 依赖宿主已有 masquerade。"),
	))
	return container.NewVBox(
		statusPanel,
		formPanel,
		panel("DNS 集成", container.NewVBox(
			body("当前版本只暴露 DNS endpoint，不抢占宿主 53 端口。把宿主 dnsmasq/NetworkManager 的 LAN 上游条件地指向该 endpoint；Causeway 停止后恢复。"),
			muted("示例：server=172.19.0.2#53（dnsmasq drop-in，仅在 Causeway healthy 时加载）"),
		)),
	)
}

func (ui *App) ConfigLANGatewayAllowProxy() bool {
	return ui.status.LANGateway.AllowProxyPort
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func splitCSV(value string) []string {
	var out []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
