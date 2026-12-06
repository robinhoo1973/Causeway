package gui

import (
	"net"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageLAN() fyne.CanvasObject {
	status := ui.status.LANGateway
	// Edit the saved config, not the inspected runtime status, so fields the
	// form does not show (bypass CIDRs, IPv6, extra interfaces) are kept.
	saved := ui.status.LANGatewayConfig
	if saved.NAT == "" && len(saved.CIDRs) == 0 && len(saved.Interfaces) == 0 {
		enabled := saved.Enabled
		saved = core.DefaultLANGatewayConfig(ui.status.DNS)
		saved.Enabled = enabled
	}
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
	enabled.SetChecked(saved.Enabled)
	currentInterface := firstString(saved.Interfaces)
	interfaceOptions := append([]string(nil), status.AvailableInterfaces...)
	if currentInterface != "" && !slices.Contains(interfaceOptions, currentInterface) {
		// Keep the configured interface selectable even when it is not a
		// current candidate, instead of silently switching to another one.
		interfaceOptions = append([]string{currentInterface}, interfaceOptions...)
	}
	interfaces := widget.NewSelect(interfaceOptions, nil)
	if currentInterface != "" {
		interfaces.SetSelected(currentInterface)
	} else if len(interfaceOptions) > 0 {
		interfaces.SetSelectedIndex(0)
	}
	cidrs := widget.NewEntry()
	cidrs.SetText(strings.Join(saved.CIDRs, ","))
	cidrs.SetPlaceHolder("192.168.50.0/24")
	nat := widget.NewSelect([]string{"external", "auto", "none"}, nil)
	nat.SetSelected(firstNonEmpty(saved.NAT, "external"))
	failMode := widget.NewSelect([]string{"open", "closed"}, nil)
	failMode.SetSelected(firstNonEmpty(saved.FailMode, "open"))
	dnsEndpoint := widget.NewEntry()
	endpointHost := firstNonEmpty(saved.DNS.Endpoint, ui.status.DNS.DNSAddress)
	if host, _, err := net.SplitHostPort(endpointHost); err == nil {
		endpointHost = host
	}
	dnsEndpoint.SetText(endpointHost)
	dnsEndpoint.SetPlaceHolder("172.19.0.2")
	allowProxy := widget.NewCheck("允许 LAN 访问本地代理端口 2080（不建议）", nil)
	allowProxy.SetChecked(saved.AllowProxyPort)

	ui.watch("lan", enabled, interfaces, cidrs, nat, failMode, dnsEndpoint, allowProxy)
	form := bounded(480, widget.NewForm(
		widget.NewFormItem("LAN 接口", interfaces),
		widget.NewFormItem("LAN CIDR", cidrs),
		widget.NewFormItem("NAT 模式", nat),
		widget.NewFormItem("失败模式", failMode),
		widget.NewFormItem("DNS endpoint", dnsEndpoint),
	))
	collect := func() core.LANGatewayConfig {
		// Rebase hidden fields on the latest saved config: another editor may
		// have changed bypass CIDRs, DNS mode/port or IPv6 while this page
		// was open, and those fields are not represented by widgets here.
		next := ui.status.LANGatewayConfig
		if next.NAT == "" && len(next.CIDRs) == 0 && len(next.Interfaces) == 0 {
			wasEnabled := next.Enabled
			next = core.DefaultLANGatewayConfig(ui.status.DNS)
			next.Enabled = wasEnabled
		}
		previousInterfaces := append([]string(nil), next.Interfaces...)
		next.Enabled = enabled.Checked
		next.Interfaces = nil
		if interfaces.Selected != "" {
			next.Interfaces = append(next.Interfaces, interfaces.Selected)
		}
		for _, name := range previousInterfaces {
			if name != currentInterface && name != interfaces.Selected {
				next.Interfaces = append(next.Interfaces, name)
			}
		}
		next.CIDRs = splitCSV(cidrs.Text)
		next.NAT = nat.Selected
		next.FailMode = failMode.Selected
		next.DNS.Endpoint = strings.TrimSpace(dnsEndpoint.Text)
		if next.DNS.Mode == "" {
			next.DNS.Mode = "external"
		}
		if next.DNS.Port == 0 {
			next.DNS.Port = 53
		}
		next.AllowProxyPort = allowProxy.Checked
		return next
	}
	save := func(btn *widget.Button, apply bool) {
		next := collect()
		run := func() {
			lanRev := ui.dirtyRevision("lan")
			ui.background(btn, func() func() {
				if err := ui.svc.SaveLANGateway(next); err != nil {
					return func() { ui.err("保存 LAN 网关失败", err) }
				}
				if !next.Enabled {
					return func() {
						ui.clearDirtyIf("lan", lanRev)
						ui.info("LAN 网关", "LAN 网关已关闭，转发规则已清理，LAN 客户端恢复直连。")
						ui.refresh()
					}
				}
				if !apply {
					return func() {
						ui.clearDirtyIf("lan", lanRev)
						ui.info("LAN 网关", "配置已保存；点击「保存并应用」后生效。")
						ui.refresh()
					}
				}
				result, err := ui.svc.Apply()
				return func() {
					ui.clearDirtyIf("lan", lanRev)
					ui.invalidatePathResults()
					ui.refresh()
					if err != nil {
						ui.err("LAN 网关已保存，但应用失败", err)
						return
					}
					ui.info("LAN 网关已启用", result.Message+"\nDNS endpoint: "+next.DNS.Endpoint)
				}
			})
		}
		switch {
		case next.Enabled && !saved.Enabled:
			ui.confirmNormal("启用 LAN 网关", "启用后 "+strings.Join(next.Interfaces, ", ")+" 上 "+strings.Join(next.CIDRs, ", ")+" 的客户端流量会经 Causeway 的节点与分流转发。确定启用？", "启用", run)
		case !next.Enabled && saved.Enabled:
			ui.confirm("关闭 LAN 网关", "关闭后会立即清理转发规则，LAN 客户端恢复直连。确定关闭？", "关闭", run)
		default:
			run()
		}
	}
	saveApply := button("保存并应用", widget.HighImportance, nil)
	saveApply.OnTapped = func() { save(saveApply, true) }
	saveOnly := button("仅保存", widget.LowImportance, nil)
	saveOnly.OnTapped = func() { save(saveOnly, false) }
	actions := container.NewHBox(saveApply, saveOnly)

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
		container.NewHBox(statusDot(healthColor), stateHeading(healthyState, healthColor), chip("fail-"+firstNonEmpty(saved.FailMode, "open"), "mixed")),
		weightedTable([]tableColumn{{title: "字段", weight: 1}, {title: "值", weight: 2}}, statusRows),
	))
	formItems := []fyne.CanvasObject{
		body("让 br-lan 等 LAN 接口的客户端透明使用 Causeway 的节点与分流。需要先启用 DNS 接管（TUN）。"),
		enabled,
		form,
		allowProxy,
	}
	if extra := len(saved.Interfaces) - 1; extra > 0 {
		formItems = append(formItems, wrappedMuted("另有 "+strings.Join(saved.Interfaces[1:], ", ")+" 已配置（界面只编辑第一个接口，保存时保留其余接口）。"))
	}
	formItems = append(formItems,
		actions,
		muted("只列出有 IPv4、不是默认路由出口、非 TUN/VPN 的接口。"),
		wrappedMuted("默认 fail-open：Causeway 停止时自动清理规则，LAN 回直连。NAT external 依赖宿主已有 masquerade。"),
	)
	return container.New(layout.NewCustomPaddedVBoxLayout(16),
		statusPanel,
		panel("LAN 网关配置", container.NewVBox(formItems...)),
		panel("DNS 集成", container.NewVBox(
			wrappedBody("当前版本只暴露 DNS endpoint，不抢占宿主 53 端口。把宿主 dnsmasq/NetworkManager 的 LAN 上游条件地指向该 endpoint；Causeway 停止后恢复。"),
			muted("示例：server=172.19.0.2#53（dnsmasq drop-in，仅在 Causeway healthy 时加载）"),
		)),
	)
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
