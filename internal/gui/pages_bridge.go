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
	bridge := cloneBridge(ui.status.Bridge)
	upstream := ui.status.Upstream
	selected := ui.bridgeMode
	if !selected.Valid() {
		selected = ui.status.NetworkMode
	}
	policyBox := container.NewVBox()
	modeButtons := map[core.NetworkMode]*widget.Button{}

	var renderPolicy func()
	renderPolicy = func() {
		mode := selected
		policy := bridge.Policies[mode]
		if policy.Mode == "" {
			policy = core.DefaultBridgeConfig().Policies[mode]
		}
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
		save := button("保存模式策略", widget.HighImportance, nil)
		save.OnTapped = func() {
			next := cloneBridge(ui.status.Bridge)
			edited := policy
			edited.Mode = mode
			edited.Exit = parseExit(exit.Selected)
			edited.DNS = parseDNS(dns.Selected)
			edited.Unmatched = parseExit(unmatched.Selected)
			edited.Portal = portal.Checked
			edited.PauseDNSBeforeAuth = pause.Checked
			edited.BlockCompanyFallback = noCompany.Checked
			edited.AutoTrust = autoTrust.Checked
			edited.AllowOverride = allowOverride.Checked
			edited.PortalDomains = splitComma(portalDomains.Text)
			edited.Fallback = parseExit(fallback.Selected)
			next.Policies[mode] = edited
			ui.background(save, func() func() {
				err := ui.svc.SaveBridge(next)
				return func() {
					if err != nil {
						ui.err("保存模式策略失败", err)
						return
					}
					ui.info("已保存", mode.Label()+"策略已写入配置；点击「应用变更」后生效。")
					ui.refresh()
				}
			})
		}
		content := container.NewVBox(
			subheading(mode.Label()+"策略"),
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
		btn := button(mode.Label(), widget.LowImportance, func() {
			selected = mode
			ui.bridgeMode = mode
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
	if modeButtons[selected] == nil {
		selected = core.NetworkModes[0]
	}
	modeButtons[selected].Importance = widget.HighImportance
	renderPolicy()
	modeCards := container.NewGridWithColumns(4)
	for _, mode := range core.NetworkModes {
		title := mode.Label()
		if mode == ui.status.NetworkMode {
			title += " · 当前"
		}
		modeCards.Add(panel("", container.NewVBox(
			subheading(title),
			wrappedBody(modeDescription(mode, bridge.Policies[mode])),
			modeButtons[mode],
		)))
	}

	host := entry(upstream.Host)
	port := entry(strconv.Itoa(upstream.Port))
	probe := entry(upstream.ProbeURL)
	upMode := widget.NewSelect([]string{"auto", "always", "direct"}, nil)
	upMode.SetSelected(firstNonEmpty(upstream.Mode, "auto"))
	upType := widget.NewSelect([]string{"http", "socks5"}, nil)
	upType.SetSelected(firstNonEmpty(upstream.Type, "http"))
	probeBtn := button("测试代理", widget.MediumImportance, nil)
	probeBtn.OnTapped = func() {
		ui.background(probeBtn, func() func() {
			result, err := ui.svc.ProbeUpstream()
			return func() {
				if err != nil {
					ui.err("代理测试失败", err)
					return
				}
				verdict := "可达"
				if !result.OK {
					verdict = "不可达"
				}
				ui.info("代理测试", fmt.Sprintf("%s · %d ms\n%s\n\n测试使用已保存的上游设置。", verdict, result.LatencyMS, result.Detail))
			}
		})
	}
	saveUpstream := button("保存出口", widget.HighImportance, nil)
	saveUpstream.OnTapped = func() {
		next := ui.status.Upstream
		portValue, err := strconv.Atoi(strings.TrimSpace(port.Text))
		if upMode.Selected != "direct" && (err != nil || portValue < 1 || portValue > 65535) {
			ui.err("保存出口失败", fmt.Errorf("代理端口必须是 1-65535 之间的数字"))
			return
		}
		next.Mode = upMode.Selected
		next.Type = upType.Selected
		next.Host = strings.TrimSpace(host.Text)
		next.Port = portValue
		next.ProbeURL = strings.TrimSpace(probe.Text)
		ui.background(saveUpstream, func() func() {
			err := ui.svc.SaveUpstream(next)
			return func() {
				if err != nil {
					ui.err("保存出口失败", err)
					return
				}
				ui.info("已保存", "上游出口已写入配置；点击「应用变更」后生效。")
				ui.refresh()
			}
		})
	}
	upstreamPanel := panel("公司代理 / 上游出口", container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("出口模式", upMode),
			widget.NewFormItem("代理地址", host),
			widget.NewFormItem("代理端口", port),
			widget.NewFormItem("协议", upType),
			widget.NewFormItem("探测 URL", probe),
		),
		container.NewHBox(probeBtn, saveUpstream),
		wrappedMuted("当网络模式的出口策略为「公司代理」时，节点经此上游出站；auto 与 always 当前行为相同，direct 表示不使用上游。本地端口 2080 不在这里设置。"),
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
	trustButton := func(mode core.NetworkMode) *widget.Button {
		btn := button("信任当前为"+mode.Label(), widget.MediumImportance, nil)
		btn.OnTapped = func() {
			ui.confirm("信任当前网络", "把当前网络指纹记为「"+mode.Label()+"」。之后回到此网络时会自动应用"+mode.Label()+"策略（出口："+exitLabel(activeBridgePolicy(bridge, mode).Exit)+"）。确定继续？", "信任", func() {
				ui.background(btn, func() func() {
					err := ui.svc.TrustNetwork(mode)
					return func() {
						ui.refresh()
						if err != nil {
							ui.err("信任失败", err)
						}
					}
				})
			})
		}
		return btn
	}
	trustedPanel := panel("已信任网络", container.NewVBox(
		dataTable([]string{"模式", "指纹"}, trustedRows),
		container.NewHBox(trustButton(core.NetworkHome), trustButton(core.NetworkHotel)),
	))
	reconcile := button("重新探测", widget.MediumImportance, nil)
	reconcile.OnTapped = func() {
		ui.background(reconcile, func() func() {
			state, err := ui.svc.ReconcileNetwork()
			return func() {
				ui.invalidatePathResults()
				ui.refresh()
				if err != nil {
					ui.err("探测失败", err)
					return
				}
				ui.info("网络探测", state.Mode.Label()+"\n"+state.Detail)
			}
		})
	}
	return container.NewVBox(
		panel("网络模式", container.NewVBox(
			modeCards,
			container.NewHBox(reconcile, muted("点击模式按钮编辑该模式策略；当前网络由指纹分类决定。")),
		)),
		policyBox,
		upstreamPanel,
		trustedPanel,
	)
}

func activeBridgePolicy(bridge core.BridgeConfig, mode core.NetworkMode) core.BridgePolicy {
	policy := bridge.Policies[mode]
	if policy.Mode == "" {
		policy = core.DefaultBridgeConfig().Policies[mode]
	}
	return policy
}

// cloneBridge copies the maps so edits never write into ui.status (and never
// into a nil map after a JSON round trip).
func cloneBridge(bridge core.BridgeConfig) core.BridgeConfig {
	policies := make(map[core.NetworkMode]core.BridgePolicy, len(bridge.Policies))
	for mode, policy := range bridge.Policies {
		policy.PortalDomains = append([]string(nil), policy.PortalDomains...)
		policies[mode] = policy
	}
	trusted := make(map[core.NetworkMode][]string, len(bridge.Trusted))
	for mode, values := range bridge.Trusted {
		trusted[mode] = append([]string(nil), values...)
	}
	bridge.Policies, bridge.Trusted = policies, trusted
	return bridge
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
