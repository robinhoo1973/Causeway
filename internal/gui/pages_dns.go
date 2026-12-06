package gui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	svcapp "github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageDNS() fyne.CanvasObject {
	dns := ui.status.DNS
	enabled := widget.NewCheck("启用 DNS 接管", nil)
	enabled.SetChecked(dns.Enabled)
	mode := widget.NewSelect([]string{"hijack", "native", "disabled"}, nil)
	mode.SetSelected(firstNonEmpty(dns.Mode, "hijack"))
	var collectDNS func() core.DNSConfig
	apply := button("保存并应用", widget.HighImportance, nil)
	apply.OnTapped = func() {
		next := collectDNS()
		dnsRev := ui.dirtyRevision("dns")
		ui.background(apply, func() func() {
			if err := ui.svc.SaveDNS(next); err != nil {
				return func() { ui.err("保存 DNS 失败", err) }
			}
			result, err := ui.svc.Apply()
			return func() {
				ui.clearDirtyIf("dns", dnsRev)
				ui.invalidatePathResults()
				ui.refresh()
				if err != nil {
					ui.err("DNS 已保存，但应用失败", err)
					return
				}
				ui.info("DNS 已应用", result.Message)
			}
		})
	}

	running := dataPlaneRunning(ui.status)
	takeover := dns.Enabled && dns.Mode == "hijack"
	stateColor, stateTitle, stateChip, tone := colorMuted, "DNS 未接管", "未接管", "mixed"
	stateBody := "DNS 接管已关闭或模式不是 hijack；系统继续使用原 DNS。"
	switch {
	case takeover && running:
		stateColor, stateTitle, stateChip, tone = colorAccent, "DNS 接管中", "TUN · hijack", "direct"
		stateBody = "系统 DNS 指向 TUN，解析按下方规则分流。实际是否泄漏请在「泄漏防护」运行测试。"
	case takeover:
		stateColor, stateTitle = colorAmber, "已启用，但数据面未运行"
		stateBody = "causeway.service 未运行，DNS 接管尚未生效；点击「保存并应用」或启动服务。"
	}
	onOff := map[bool]string{true: "开启", false: "关闭"}
	statusTab := container.NewVBox(
		panel("接管状态", container.NewVBox(
			container.NewHBox(statusDot(stateColor), stateHeading(stateTitle, stateColor), chip(stateChip, tone)),
			wrappedBody(stateBody),
			kv("TUN", dns.TUNAddress, "DNS 地址", dns.DNSAddress,
				"严格路由", onOff[dns.StrictRoute],
				"解析策略", firstNonEmpty(dns.Strategy, "prefer_ipv4")),
		)),
	)

	domestic := entry(dns.Domestic.Address)
	remote := entry(dns.Remote.Address)
	bootstrap := entry(dns.Bootstrap.Address)
	company := entry(dns.Company.Address)
	saveUpstreams := button("保存上游", widget.MediumImportance, nil)
	saveUpstreams.OnTapped = func() {
		ui.saveDNS(saveUpstreams, collectDNS(), "DNS 上游配置已写入；点击「保存并应用」后生效。")
	}
	upstreamTab := container.NewVBox(
		panel("国内 DNS", container.NewVBox(bounded(420, field("地址", domestic)), muted("UDP · 直连"))),
		panel("远端 DNS", container.NewVBox(bounded(420, field("地址", remote)), muted("DoH · 经节点 · 用 Bootstrap 解析主机名"))),
		panel("Bootstrap DNS", container.NewVBox(bounded(420, field("地址", bootstrap)), muted("直连；用于解析远端 DoH 主机名。"))),
		panel("公司内网 DNS", container.NewVBox(bounded(420, field("地址", company)), muted("留空表示不使用；网络策略 DNS 为「原 DNS」时作为默认解析。"))),
		container.NewHBox(saveUpstreams),
	)

	rulesTab := container.NewVBox(
		panel("解析顺序（当前网络模式："+ui.status.NetworkMode.Label()+"）", weightedTable([]tableColumn{{title: "#", weight: 0.5, align: fyne.TextAlignTrailing}, {title: "匹配", weight: 2}, {title: "动作", weight: 1}, {title: "解析服务器", weight: 2}}, dnsRuleRows(ui.status))),
		wrappedMuted("规则集未就绪时对应行不参与匹配；DNS 接管关闭时以上规则都不生效。"),
	)

	// These options are saved but the runtime config does not use them yet.
	ipv6 := checkbox("IPv6 解析（尚未生效）", dns.IPv6)
	fakeIP := checkbox("FakeIP", dns.FakeIP)
	cache := checkbox("DNS 缓存（尚未生效）", dns.Cache)
	failClosed := checkbox("失败关闭（尚未生效）", dns.FailClosed)
	blockDoT := checkbox("阻断 DoT 853（尚未生效）", dns.BlockDoT)
	blockDoH := checkbox("阻断已知 DoH（尚未生效）", dns.BlockKnownDoH)
	portal := checkbox("门户放行（尚未生效）", dns.PortalBypass)
	strict := checkbox("严格路由（strict_route）", dns.StrictRoute)
	saveProtect := button("保存防护设置", widget.MediumImportance, nil)
	saveProtect.OnTapped = func() {
		ui.saveDNS(saveProtect, collectDNS(), "DNS 防护设置已写入；点击「保存并应用」后生效。")
	}

	// One collector for every save on this page. Saving the upstreams or the
	// protection tab must not silently abandon edits made in another tab.
	collectDNS = func() core.DNSConfig {
		next := ui.status.DNS
		next.Enabled = enabled.Checked
		// An out-of-enum stored mode leaves the Select empty; keep it so the
		// save fails validation instead of Normalize silently rewriting it.
		if mode.Selected != "" {
			next.Mode = mode.Selected
		}
		next.Domestic.Address = trimmed(domestic)
		next.Remote.Address = trimmed(remote)
		next.Bootstrap.Address = trimmed(bootstrap)
		next.Company.Address = trimmed(company)
		next.Company.Enabled = next.Company.Address != ""
		next.IPv6 = ipv6.Checked
		next.FakeIP = fakeIP.Checked
		next.Cache = cache.Checked
		next.FailClosed = failClosed.Checked
		next.BlockDoT = blockDoT.Checked
		next.BlockKnownDoH = blockDoH.Checked
		next.PortalBypass = portal.Checked
		next.StrictRoute = strict.Checked
		return next
	}

	ui.watch("dns", enabled, mode, domestic, remote, bootstrap, company,
		ipv6, fakeIP, cache, failClosed, blockDoT, blockDoH, portal, strict)

	ui.leakBox = container.NewVBox()
	ui.renderLeakResult()
	leakTest := button("运行泄漏测试", widget.MediumImportance, nil)
	leakTest.OnTapped = func() {
		ui.background(leakTest, func() func() {
			result, err := ui.svc.DNSLeakTest()
			return func() {
				if err != nil {
					ui.err("泄漏测试失败", err)
					return
				}
				ui.leak, ui.leakAt = &result, time.Now()
				ui.renderLeakResult()
			}
		})
	}
	restore := button("恢复系统 DNS", widget.DangerImportance, nil)
	restore.OnTapped = func() {
		ui.confirm("恢复系统 DNS", "将把系统 DNS 设置恢复为接管前的备份。数据面仍在运行时，下次「应用变更」或服务重启会再次接管。确定继续？", "恢复", func() {
			ui.background(restore, func() func() {
				message, err := ui.svc.RestoreDNS()
				return func() {
					ui.invalidatePathResults()
					ui.refresh()
					if err != nil {
						ui.err("恢复失败", err)
						return
					}
					ui.info("已恢复", message)
				}
			})
		})
	}
	protectTab := container.NewVBox(
		panel("防泄漏", container.NewVBox(
			ipv6, fakeIP, cache, failClosed, blockDoT, blockDoH, portal, strict,
			wrappedMuted("标注「尚未生效」的选项会保存到配置，但当前版本的运行配置还不使用它们；泄漏测试会把它们标为「未验证」。"),
			container.NewHBox(saveProtect),
		)),
		panel("泄漏测试", container.NewVBox(
			ui.leakBox,
			container.NewHBox(leakTest, restore),
		)),
	)

	tabs := ui.tabs("dns",
		container.NewTabItem("运行状态", statusTab),
		container.NewTabItem("上游配置", upstreamTab),
		container.NewTabItem("分流规则", rulesTab),
		container.NewTabItem("泄漏防护", protectTab),
	)
	return container.New(layout.NewCustomPaddedVBoxLayout(16),
		panel("DNS 接管", container.NewVBox(
			container.NewHBox(enabled, mode, apply),
			muted(fmt.Sprintf("TUN %s · DNS %s · 平台 %s", dns.TUNAddress, dns.DNSAddress, ui.status.Platform)),
		)),
		tabs,
	)
}

func (ui *App) saveDNS(btn *widget.Button, dns core.DNSConfig, message string) {
	dnsRev := ui.dirtyRevision("dns")
	ui.background(btn, func() func() {
		err := ui.svc.SaveDNS(dns)
		return func() {
			if err != nil {
				ui.err("保存 DNS 失败", err)
				return
			}
			ui.clearDirtyIf("dns", dnsRev)
			ui.invalidatePathResults()
			ui.info("已保存", message)
			ui.refresh()
		}
	})
}

func (ui *App) renderLeakResult() {
	if ui.leakBox == nil {
		return
	}
	ui.leakBox.Objects = []fyne.CanvasObject{ui.leakResultView()}
	ui.leakBox.Refresh()
}

// leakResultView renders the last leak test; "unverified" checks are shown
// as such and never as passed.
func (ui *App) leakResultView() fyne.CanvasObject {
	if ui.leak == nil {
		return container.NewVBox(
			container.NewHBox(statusDot(colorMuted), body("尚未测试")),
			wrappedMuted("测试检查数据面、TUN 与 DNS 接管配置；无法在当前平台确认的保护会标为「未验证」。应用、恢复 DNS、停止或重启服务后需要重新测试。"),
		)
	}
	failed, unverified := 0, 0
	rows := make([][]string, 0, len(ui.leak.Checks))
	for _, check := range ui.leak.Checks {
		state := "PASS"
		switch {
		case check.Status == svcapp.LeakUnverified:
			state = "未验证"
			unverified++
		case !check.OK || check.Status == svcapp.LeakFail:
			state = "FAIL"
			failed++
		}
		rows = append(rows, []string{state, check.Name, check.Detail})
	}
	color, summary := colorAccent, "全部通过"
	switch {
	case failed > 0:
		color, summary = colorRed, fmt.Sprintf("发现问题 · %d 项失败", failed)
	case unverified > 0:
		color, summary = colorAmber, fmt.Sprintf("未完全验证 · %d 项无法验证", unverified)
	}
	return container.NewVBox(
		container.NewHBox(statusDot(color), subheading(summary), muted("测试于 "+ui.leakAt.Format("15:04:05"))),
		weightedTable([]tableColumn{{title: "结果", weight: 0.6}, {title: "检查项", weight: 1.4}, {title: "说明", weight: 3}}, rows),
		wrappedMuted("「未验证」表示当前平台或运行时无法确认该保护，不代表已生效。"),
	)
}

// dnsRuleRows mirrors the DNS rules that core.buildDNS generates.
func dnsRuleRows(status svcapp.ServiceStatus) [][]string {
	dns := status.DNS
	domestic := firstNonEmpty(dns.Domestic.Address, "未配置")
	remote := firstNonEmpty(dns.Remote.Address, "未配置") + " · 经节点"
	rows := [][]string{
		{"门户 / 本地域名", "直连解析", domestic},
		{"中国域名（chnlist / geosite-cn）", "直连解析", domestic},
	}
	if status.Split.Adblock {
		rows = append(rows, []string{"广告域名（adlist / geosite-ads）", "拦截", "DROP"})
	}
	rows = append(rows, []string{"海外域名（gfwlist / geolocation-!cn）", "经节点解析", remote})
	policy := status.Bridge.Policy(status.NetworkMode)
	final := []string{"其余域名", "经节点解析", remote}
	switch {
	case policy.DNS == core.DNSBlock:
		final = []string{"其余域名", "拦截", "网络策略 DNS 为阻断"}
	case policy.DNS == core.DNSDomestic:
		final = []string{"其余域名", "直连解析", domestic}
	case policy.DNS == core.DNSCompany && dns.Company.Enabled && dns.Company.Address != "":
		final = []string{"其余域名", "公司 DNS", dns.Company.Address}
	}
	rows = append(rows, final)
	for i := range rows {
		rows[i] = append([]string{fmt.Sprintf("%02d", i+1)}, rows[i]...)
	}
	return rows
}

func trimmed(e *widget.Entry) string {
	return strings.TrimSpace(e.Text)
}

func entry(value string) *widget.Entry {
	e := widget.NewEntry()
	e.SetText(value)
	return e
}

func checkbox(label string, checked bool) *widget.Check {
	c := widget.NewCheck(label, nil)
	c.SetChecked(checked)
	return c
}
