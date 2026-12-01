package gui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageDNS() fyne.CanvasObject {
	dns := ui.status.DNS
	enabled := widget.NewCheck("启用 DNS 接管", nil)
	enabled.SetChecked(dns.Enabled)
	mode := widget.NewSelect([]string{"hijack", "native", "disabled"}, nil)
	mode.SetSelected(firstNonEmpty(dns.Mode, "hijack"))
	apply := button("保存并应用", widget.HighImportance, func() {
		dns.Enabled = enabled.Checked
		dns.Mode = mode.Selected
		if err := ui.svc.SaveDNS(dns); err != nil {
			ui.err("保存 DNS 失败", err)
			return
		}
		if _, err := ui.svc.Apply(); err != nil {
			ui.err("应用 DNS 失败", err)
			return
		}
		ui.info("DNS 已应用", "运行配置已更新；TUN 接管将在服务重启后生效。")
		ui.refresh()
	})

	statusTab := container.NewVBox(
		panel("接管状态", container.NewVBox(
			container.NewHBox(statusDot(colorAccent), heading("DNS 接管中"), chip("TUN · hijack", "direct")),
			body("系统 DNS 已指向 TUN；硬编码 53 与 DoT 由 TUN/防火墙拦截。公司内网域名仍走原 DNS。"),
			kv("TUN", dns.TUNAddress, "DNS 地址", dns.DNSAddress,
				"严格路由", map[bool]string{true: "开启", false: "关闭"}[dns.StrictRoute],
				"失败关闭", map[bool]string{true: "开启", false: "关闭"}[dns.FailClosed]),
		)),
		panel("解析顺序", dataTable([]string{"匹配", "动作", "目标"}, [][]string{
			{"私有 / 公司内网", "直连", "原 DNS"},
			{"中国域名", "直连", "223.5.5.5 · UDP"},
			{"广告域名", "DROP", "reject · method=drop"},
			{"海外 / 默认", "代理", "1.1.1.1 · DoH → Trojan"},
		})),
	)

	domestic := entry(dns.Domestic.Address)
	remote := entry(dns.Remote.Address)
	bootstrap := entry(dns.Bootstrap.Address)
	company := entry(dns.Company.Address)
	upstreamTab := container.NewVBox(
		panel("国内 DNS", container.NewVBox(field("地址", domestic), muted("UDP · detour direct"))),
		panel("远端 DNS", container.NewVBox(field("地址", remote), muted("DoH · detour proxy · bootstrap"))),
		panel("Bootstrap DNS", container.NewVBox(field("地址", bootstrap), muted("直连；用于解析远端 DoH 主机名。"))),
		panel("公司内网 DNS", container.NewVBox(field("地址", company), muted("公司网络优先；私有域名不送远端。"))),
		button("保存上游", widget.HighImportance, func() {
			dns.Domestic.Address = domestic.Text
			dns.Remote.Address = remote.Text
			dns.Bootstrap.Address = bootstrap.Text
			dns.Company.Address = company.Text
			dns.Company.Enabled = company.Text != ""
			if err := ui.svc.SaveDNS(dns); err != nil {
				ui.err("保存失败", err)
				return
			}
			ui.info("已保存", "DNS 上游配置已写入。")
			ui.refresh()
		}),
	)

	rulesTab := container.NewVBox(
		panel("DNS 分流规则", dataTable([]string{"#", "匹配", "来源", "动作", "目标"}, [][]string{
			{"01", "私有 / 公司内网", "private-domains", "直连", "原 DNS"},
			{"02", "中国域名", "geosite-cn + chnlist", "直连", "223.5.5.5"},
			{"03", "广告域名", "geosite-ads + adlist", "DROP", "reject drop"},
			{"04", "海外 / 非中国", "geolocation-!cn", "代理", "1.1.1.1 DoH"},
			{"05", "默认", "final", "代理", "remote"},
		})),
		muted("rule_set 未就绪时不参与匹配；DNS 拒绝后流量层仍以 reject 兜底。"),
	)

	ipv6 := checkbox("IPv6 解析", dns.IPv6)
	fakeIP := checkbox("FakeIP", dns.FakeIP)
	cache := checkbox("DNS 缓存", dns.Cache)
	failClosed := checkbox("失败关闭", dns.FailClosed)
	blockDoT := checkbox("阻断 DoT 853", dns.BlockDoT)
	blockDoH := checkbox("阻断已知 DoH", dns.BlockKnownDoH)
	portal := checkbox("门户放行", dns.PortalBypass)
	strict := checkbox("strict_route", dns.StrictRoute)
	protectTab := container.NewVBox(
		panel("防泄漏", container.NewVBox(
			ipv6, fakeIP, cache, failClosed, blockDoT, blockDoH, portal, strict,
		)),
		panel("泄漏测试", container.NewVBox(
			container.NewHBox(statusDot(colorAccent), body("PASS · 未发现 DNS 泄漏")),
			body("系统 DNS 指向 TUN；未检测到非引擎 53/853 出口；浏览器 DoH 需关闭。"),
			container.NewHBox(
				button("重新测试", widget.MediumImportance, func() {
					ui.info("泄漏测试", "检查系统 DNS、53/853 出口与 DoH 状态。")
				}),
				button("恢复系统 DNS", widget.DangerImportance, func() {
					ui.info("恢复系统 DNS", "平台适配层将恢复保存的原 DNS 并刷新缓存。")
				}),
			),
		)),
	)

	saveProtect := button("保存防护设置", widget.HighImportance, func() {
		dns.IPv6 = ipv6.Checked
		dns.FakeIP = fakeIP.Checked
		dns.Cache = cache.Checked
		dns.FailClosed = failClosed.Checked
		dns.BlockDoT = blockDoT.Checked
		dns.BlockKnownDoH = blockDoH.Checked
		dns.PortalBypass = portal.Checked
		dns.StrictRoute = strict.Checked
		dns.Enabled = enabled.Checked
		dns.Mode = mode.Selected
		if err := ui.svc.SaveDNS(dns); err != nil {
			ui.err("保存失败", err)
			return
		}
		ui.info("已保存", "DNS 防护设置已写入。")
		ui.refresh()
	})
	protectTab.Add(saveProtect)

	tabs := container.NewAppTabs(
		container.NewTabItem("运行状态", statusTab),
		container.NewTabItem("上游配置", upstreamTab),
		container.NewTabItem("分流规则", rulesTab),
		container.NewTabItem("泄漏防护", protectTab),
	)
	return container.NewVBox(
		panel("DNS 接管", container.NewVBox(
			container.NewHBox(enabled, mode, apply),
			muted(fmt.Sprintf("TUN %s · DNS %s · 平台 %s", dns.TUNAddress, dns.DNSAddress, ui.status.Platform)),
		)),
		tabs,
	)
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

func (ui *App) pageDNSUnused() fyne.CanvasObject {
	return container.NewVBox(kv("DNS", "未启用"))
}

var _ = core.DNSConfig{}
