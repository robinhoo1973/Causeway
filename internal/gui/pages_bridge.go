package gui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageBridge() fyne.CanvasObject {
	bridge := ui.status.Bridge
	upstream := ui.status.Upstream
	selected := ui.status.NetworkMode
	policyBox := container.NewVBox()
	modeButtons := map[core.NetworkMode]*widget.Button{}

	var renderPolicy func()
	renderPolicy = func() {
		policy := bridge.Policies[selected]
		exit := widget.NewSelect(exitLabels(), nil)
		exit.SetSelected(exitLabel(policy.Exit))
		dns := widget.NewSelect(dnsLabels(), nil)
		dns.SetSelected(dnsLabel(policy.DNS))
		unmatched := widget.NewSelect(exitLabels(), nil)
		unmatched.SetSelected(exitLabel(policy.Unmatched))
		portal := checkbox("门户认证", policy.Portal)
		pause := checkbox("认证前暂停 DNS 接管", policy.PauseDNSBeforeAuth)
		noCompany := checkbox("禁止回退公司代理", policy.BlockCompanyFallback)
		autoTrust := checkbox("自动信任", policy.AutoTrust)
		allowOverride := checkbox("允许覆盖默认策略", policy.AllowOverride)
		portalDomains := widget.NewEntry()
		portalDomains.SetText(strings.Join(policy.PortalDomains, ", "))
		fallback := widget.NewSelect(exitLabels(), nil)
		fallback.SetSelected(exitLabel(policy.Fallback))
		save := button("保存模式策略", widget.HighImportance, func() {
			policy.Exit = parseExit(exit.Selected)
			policy.DNS = parseDNS(dns.Selected)
			policy.Unmatched = parseExit(unmatched.Selected)
			policy.Portal = portal.Checked
			policy.PauseDNSBeforeAuth = pause.Checked
			policy.BlockCompanyFallback = noCompany.Checked
			policy.AutoTrust = autoTrust.Checked
			policy.AllowOverride = allowOverride.Checked
			policy.PortalDomains = splitComma(portalDomains.Text)
			policy.Fallback = parseExit(fallback.Selected)
			bridge.Policies[selected] = policy
			if err := ui.svc.SaveBridge(bridge); err != nil {
				ui.err("保存模式策略失败", err)
				return
			}
			ui.info("已保存", selected.Label()+"策略已写入配置。")
			ui.refresh()
		})
		content := container.NewVBox(
			subheading(selected.Label()+"策略"),
			widget.NewForm(
				widget.NewFormItem("出口策略", exit),
				widget.NewFormItem("DNS 策略", dns),
				widget.NewFormItem("未命中流量", unmatched),
				widget.NewFormItem("回退策略", fallback),
			),
			portal, pause, noCompany, autoTrust, allowOverride,
			field("门户域名放行", portalDomains),
			save,
		)
		policyBox.Objects = []fyne.CanvasObject{panel("模式策略", content)}
		policyBox.Refresh()
	}
	for _, mode := range core.NetworkModes {
		mode := mode
		btn := button(mode.Label(), widget.MediumImportance, func() {
			selected = mode
			for key, item := range modeButtons {
				if key == mode {
					item.Importance = widget.HighImportance
				} else {
					item.Importance = widget.LowImportance
				}
				item.Refresh()
			}
			renderPolicy()
		})
		modeButtons[mode] = btn
	}
	renderPolicy()
	modeCards := container.NewGridWithColumns(4)
	for _, mode := range core.NetworkModes {
		policy := bridge.Policies[mode]
		modeCards.Add(panel("", container.NewVBox(
			subheading(mode.Label()),
			wrappedBody(modeDescription(mode, policy)),
			modeButtons[mode],
		)))
	}
	modeButtons[selected].Importance = widget.HighImportance

	host := entry(upstream.Host)
	port := entry(strconv.Itoa(upstream.Port))
	probe := entry(upstream.ProbeURL)
	upMode := widget.NewSelect([]string{"auto", "always", "direct"}, nil)
	upMode.SetSelected(firstNonEmpty(upstream.Mode, "auto"))
	upType := widget.NewSelect([]string{"http", "socks5"}, nil)
	upType.SetSelected(firstNonEmpty(upstream.Type, "http"))
	upstreamPanel := panel("公司代理 / 上游出口", container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("出口模式", upMode),
			widget.NewFormItem("代理地址", host),
			widget.NewFormItem("代理端口", port),
			widget.NewFormItem("协议", upType),
			widget.NewFormItem("探测 URL", probe),
		),
		container.NewHBox(
			button("测试代理", widget.MediumImportance, func() {
				result, err := ui.svc.ProbeUpstream()
				if err != nil {
					ui.err("代理测试失败", err)
					return
				}
				ui.info("代理测试", fmt.Sprintf("ok=%v · %d ms\n%s", result.OK, result.LatencyMS, result.Detail))
			}),
			button("保存出口", widget.HighImportance, func() {
				portValue, _ := strconv.Atoi(strings.TrimSpace(port.Text))
				upstream.Mode = upMode.Selected
				upstream.Type = upType.Selected
				upstream.Host = strings.TrimSpace(host.Text)
				upstream.Port = portValue
				upstream.ProbeURL = strings.TrimSpace(probe.Text)
				if err := ui.svc.SaveUpstream(upstream); err != nil {
					ui.err("保存出口失败", err)
					return
				}
				ui.info("已保存", "上游出口已写入配置；需重新应用。")
				ui.refresh()
			}),
		),
		muted("此地址同时用于 Trojan detour 与桥接探活；本地端口 2080/2081/2084 不在这里设置。"),
	))

	trustedRows := [][]string{}
	for _, mode := range core.NetworkModes {
		for _, value := range bridge.Trusted[mode] {
			trustedRows = append(trustedRows, []string{mode.Label(), value})
		}
	}
	if len(trustedRows) == 0 {
		trustedRows = [][]string{{"提示", "尚无已信任网络"}}
	}
	trustedPanel := panel("已信任网络", container.NewVBox(
		dataTable([]string{"模式", "指纹"}, trustedRows),
		container.NewHBox(
			button("信任当前为家庭", widget.MediumImportance, func() {
				if err := ui.svc.TrustNetwork(core.NetworkHome); err != nil {
					ui.err("信任失败", err)
				}
				ui.refresh()
			}),
			button("信任当前为酒店", widget.MediumImportance, func() {
				if err := ui.svc.TrustNetwork(core.NetworkHotel); err != nil {
					ui.err("信任失败", err)
				}
				ui.refresh()
			}),
		),
	))
	return container.NewVBox(
		panel("网络模式", container.NewVBox(
			modeCards,
			container.NewHBox(
				button("重新探测", widget.MediumImportance, func() {
					state, err := ui.svc.ReconcileNetwork()
					if err != nil {
						ui.err("探测失败", err)
						return
					}
					ui.info("网络探测", state.Mode.Label()+"\n"+state.Detail)
					ui.refresh()
				}),
				muted("点击模式按钮编辑该模式策略；当前网络由指纹分类决定。"),
			),
		)),
		policyBox,
		upstreamPanel,
		trustedPanel,
	)
}

func modeDescription(mode core.NetworkMode, policy core.BridgePolicy) string {
	switch mode {
	case core.NetworkOffice:
		return "公司代理可达；Trojan 经 HTTP CONNECT 出站。"
	case core.NetworkHome:
		return "已信任家庭指纹；默认直连，可改为公司代理或自定义。"
	case core.NetworkHotel:
		return "门户认证网络；先放行网关门户，认证后直连 Trojan。"
	default:
		return "未识别网络；默认阻断，可显式覆盖。"
	}
}

func exitLabels() []string {
	return []string{"公司代理", "直连", "阻断"}
}

func exitLabel(value core.ExitPolicy) string {
	switch value {
	case core.ExitCompany:
		return "公司代理"
	case core.ExitDirect:
		return "直连"
	case core.ExitBlock:
		return "阻断"
	default:
		return "阻断"
	}
}

func parseExit(value string) core.ExitPolicy {
	switch value {
	case "公司代理":
		return core.ExitCompany
	case "直连":
		return core.ExitDirect
	default:
		return core.ExitBlock
	}
}

func dnsLabels() []string {
	return []string{"原 DNS", "国内直连", "远端代理", "阻断", "门户放行", "原 DHCP"}
}

func dnsLabel(value core.DNSMode) string {
	switch value {
	case core.DNSCompany:
		return "原 DNS"
	case core.DNSDomestic:
		return "国内直连"
	case core.DNSRemote:
		return "远端代理"
	case core.DNSBlock:
		return "阻断"
	case core.DNSPortal:
		return "门户放行"
	case core.DNSDHCP:
		return "原 DHCP"
	default:
		return "阻断"
	}
}

func parseDNS(value string) core.DNSMode {
	switch value {
	case "原 DNS":
		return core.DNSCompany
	case "国内直连":
		return core.DNSDomestic
	case "远端代理":
		return core.DNSRemote
	case "门户放行":
		return core.DNSPortal
	case "原 DHCP":
		return core.DNSDHCP
	default:
		return core.DNSBlock
	}
}

func splitComma(value string) []string {
	var out []string
	seen := map[string]bool{}
	for _, item := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
		item = strings.TrimSpace(item)
		if item != "" && !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}
