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

func (ui *App) pageRules() fyne.CanvasObject {
	split := ui.status.Split
	applyBar := container.NewHBox(
		button("保存并应用", widget.HighImportance, func() {
			result, err := ui.svc.Apply()
			if err != nil {
				ui.err("应用失败", err)
				return
			}
			ui.info("已应用", result.Message)
			ui.refresh()
		}),
		button("停止分流", widget.DangerImportance, func() {
			if err := ui.svc.StopService(); err != nil {
				ui.err("停止失败", err)
				return
			}
			ui.info("已停止", "causeway.service 已停止；系统路径恢复由平台适配层处理。")
			ui.refresh()
		}),
	)

	flowTab := ui.rulesFlowTab(split.Mode)
	policyTab := ui.rulesPolicyTab(split.Policy)
	sourcesTab := ui.rulesSourcesTab(ui.status.Sources)
	testTab := ui.rulesTestTab()

	tabs := container.NewAppTabs(
		container.NewTabItem("执行流程", flowTab),
		container.NewTabItem("用户策略", policyTab),
		container.NewTabItem("规则数据源", sourcesTab),
		container.NewTabItem("测试与编译", testTab),
	)
	tabs.SetTabLocation(container.TabLocationTop)
	modeCards := container.NewGridWithColumns(5)
	for _, mode := range core.SplitModes {
		mode := mode
		btn := button(mode.Label(), widget.MediumImportance, func() {
			split.Mode = mode
			if err := ui.svc.SaveSplit(split); err != nil {
				ui.err("保存模式失败", err)
				return
			}
			ui.refresh()
		})
		if mode == split.Mode {
			btn.Importance = widget.HighImportance
		}
		modeCards.Add(panel("", container.NewVBox(
			btn,
			wrappedMuted(modeCardDescription(mode)),
		)))
	}
	return container.NewVBox(
		panel("分流模式", container.NewVBox(
			modeCards,
			muted("五个模式固定；切换后仅改变查看与编译结果，保存并应用后才重载数据面。"),
		)),
		applyBar,
		tabs,
	)
}

func (ui *App) rulesFlowTab(mode core.SplitMode) fyne.CanvasObject {
	type row struct{ action, name, detail, target string }
	rows := []row{
		{"直连", "系统规则", "私有地址 / 回环 / 上游连接", "固定"},
		{"拦截", "广告拦截", "adlist + GeoSite 广告分类", "DROP"},
		{"混合", "用户定义", "代理 / 直连 / 拦截三动作组", "可编辑"},
	}
	switch mode {
	case core.ModeOverseas:
		rows = append(rows,
			row{"代理", "GFW 代理", "gfwlist + geolocation-!cn", "固定"},
			row{"直连", "境内直连", "chnlist + chnroute + GeoIP CN", "固定"},
			row{"代理", "未命中流量", "非中国流量走代理", "FINAL"},
		)
	case core.ModeTravel:
		rows = append(rows,
			row{"代理", "境内代理", "chnlist + chnroute + GeoIP CN", "固定"},
			row{"直连", "未命中流量", "其余流量直连", "FINAL"},
		)
	case core.ModeGlobal:
		rows = append(rows, row{"代理", "未命中流量", "全部走代理", "FINAL"})
	case core.ModeDirect:
		rows = append(rows, row{"直连", "未命中流量", "全部保持原路径", "FINAL"})
	default:
		rows = append(rows,
			row{"代理", "GFW 代理", "gfwlist + geolocation-!cn", "固定"},
			row{"直连", "未命中流量", "未命中流量直连", "FINAL"},
		)
	}
	data := make([][]string, 0, len(rows))
	for _, item := range rows {
		data = append(data, []string{item.action, item.name, item.detail, item.target})
	}
	return container.NewVBox(
		panel("执行流程 · "+mode.Label(), dataTable([]string{"动作", "名称", "说明", "状态"}, data)),
		muted("顺序自上而下，首个命中生效。拦截由数据面执行 DROP；调度由 causewayd 内置。"),
	)
}

func (ui *App) rulesPolicyTab(policy core.UserPolicy) fyne.CanvasObject {
	sections := container.NewVBox()
	type editor struct {
		action       core.Action
		domains, ips *widget.Entry
	}
	var editors []editor
	for _, item := range []struct {
		action core.Action
		label  string
		tone   string
	}{
		{core.ActionProxy, "代理", "proxy"},
		{core.ActionDirect, "直连", "direct"},
		{core.ActionBlock, "拦截", "block"},
	} {
		domains := widget.NewMultiLineEntry()
		domains.SetMinRowsVisible(5)
		domains.SetText(strings.Join(policy.Domains[item.action], "\n"))
		ips := widget.NewMultiLineEntry()
		ips.SetMinRowsVisible(3)
		ips.SetText(strings.Join(policy.IPs[item.action], "\n"))
		editors = append(editors, editor{action: item.action, domains: domains, ips: ips})
		sections.Add(panel(item.label+" · "+strconv.Itoa(policy.Count(item.action))+" 条", container.NewVBox(
			field("域名（每行一项）", domains),
			field("IP / CIDR（每行一项）", ips),
		)))
	}
	save := button("保存用户策略", widget.HighImportance, func() {
		for _, ed := range editors {
			policy.Domains[ed.action] = splitLines(ed.domains.Text)
			policy.IPs[ed.action] = splitLines(ed.ips.Text)
		}
		split := ui.status.Split
		split.Policy = policy
		if err := ui.svc.SaveSplit(split); err != nil {
			ui.err("保存策略失败", err)
			return
		}
		ui.info("已保存", "用户策略已写入配置；保存并应用后生效。")
		ui.refresh()
	})
	return container.NewVBox(
		panel("动作组编辑", container.NewVBox(
			muted("同一规则只属于一个动作组；旧版强制清单归入代理，绕过清单归入直连。"),
			sections,
			save,
		)),
	)
}

func (ui *App) rulesSourcesTab(sources core.SourceConfig) fyne.CanvasObject {
	rowsFor := func(cfg core.SourceConfig) [][]string {
		rows := [][]string{}
		for _, source := range cfg.Sources {
			rows = append(rows, []string{
				source.Category.Label(), source.Name, source.Format,
				strconv.FormatInt(source.Count, 10), humanBytes(source.Size),
				core.SourceStatusLabel(source.Status),
			})
		}
		if len(rows) == 0 {
			rows = [][]string{{"提示", "没有数据源", "", "", "", ""}}
		}
		return rows
	}
	statusHost := container.NewStack(dataTable([]string{"类别", "数据源", "格式", "条目", "大小", "状态"}, rowsFor(sources)))
	ready := muted(strconv.Itoa(sources.Ready()) + "/" + strconv.Itoa(sources.Total()) + " 就绪")
	progress := widget.NewProgressBarInfinite()
	progress.Hide()
	progressBox := container.NewGridWrap(fyne.NewSize(160, 18), progress)
	progressBox.Hide()
	updateStatus := muted("同类多个 URL 会合并去重；内容未变化时不重写规则。GeoIP/GeoSite 转换可能较慢。")
	updateStatus.Wrapping = fyne.TextWrapWord
	update := button("更新全部", widget.HighImportance, nil)
	updating := false
	update.OnTapped = func() {
		if updating {
			return
		}
		updating = true
		update.Disable()
		update.SetText("更新中…")
		progressBox.Show()
		progress.Show()
		updateStatus.SetText("正在下载并编译数据源，请勿关闭窗口…")
		go func() {
			message, err := ui.svc.RefreshSources()
			next := ui.svc.Status()
			fyne.Do(func() {
				updating = false
				update.Enable()
				update.SetText("更新全部")
				progress.Hide()
				progressBox.Hide()
				ui.status = next
				statusHost.Objects = []fyne.CanvasObject{
					dataTable([]string{"类别", "数据源", "格式", "条目", "大小", "状态"}, rowsFor(next.Sources)),
				}
				statusHost.Refresh()
				ready.SetText(strconv.Itoa(next.Sources.Ready()) + "/" + strconv.Itoa(next.Sources.Total()) + " 就绪")
				updateStatus.SetText(message)
				if err != nil {
					ui.err("更新完成但有失败", err)
				}
			})
		}()
	}
	updateTime := entry(firstNonEmpty(sources.UpdateTime, "04:00"))
	autoUpdate := checkbox("自动更新（每周一至周日）", sources.Auto)
	statusPanel := panel("下载状态", container.NewVBox(
		container.NewHBox(update, progressBox, ready),
		updateStatus,
		statusHost,
		widget.NewSeparator(),
		container.NewGridWithColumns(2,
			field("更新时间", updateTime),
			autoUpdate,
		),
		button("保存更新计划", widget.MediumImportance, func() {
			sources.UpdateTime = strings.TrimSpace(updateTime.Text)
			sources.Auto = autoUpdate.Checked
			if err := ui.svc.SaveSources(sources); err != nil {
				ui.err("保存失败", err)
				return
			}
			ui.info("已保存", "数据源更新计划已写入。")
			ui.refresh()
		}),
	))

	rows := container.NewVBox()
	type sourceEditor struct {
		source *core.Source
		url    *widget.Entry
		on     *widget.Check
	}
	var editors []sourceEditor
	for i := range sources.Sources {
		source := &sources.Sources[i]
		urlEntry := widget.NewEntry()
		urlEntry.SetText(source.URL)
		check := widget.NewCheck(source.Category.Label(), nil)
		check.SetChecked(source.Enabled)
		row := container.NewBorder(nil, nil, check,
			chip(core.SourceStatusLabel(source.Status), sourceTone(source.Status)), urlEntry)
		rows.Add(panel(source.Name, container.NewVBox(row, muted(source.Format))))
		editors = append(editors, sourceEditor{source: source, url: urlEntry, on: check})
	}
	save := button("保存数据源", widget.HighImportance, func() {
		for _, ed := range editors {
			ed.source.URL = strings.TrimSpace(ed.url.Text)
			ed.source.Enabled = ed.on.Checked
		}
		if err := ui.svc.SaveSources(sources); err != nil {
			ui.err("保存数据源失败", err)
			return
		}
		ui.info("已保存", "数据源配置已保存。")
		ui.refresh()
	})
	addURL := widget.NewEntry()
	addURL.SetPlaceHolder("https://example.com/rules.txt")
	category := widget.NewSelect(func() []string {
		out := []string{}
		for _, item := range core.SourceCategories {
			out = append(out, item.Label())
		}
		return out
	}(), nil)
	category.SetSelected(core.SourceChnlist.Label())
	add := button("添加 URL", widget.MediumImportance, func() {
		value := strings.TrimSpace(addURL.Text)
		if _, ok := core.NormalizeURL(value); !ok {
			ui.err("添加失败", fmt.Errorf("必须是 HTTPS URL"))
			return
		}
		for _, item := range core.SourceCategories {
			if item.Label() == category.Selected {
				sources.Sources = append(sources.Sources, core.Source{
					Category: item, Name: value, URL: value, Enabled: true, Status: "未下载",
				})
				break
			}
		}
		if err := ui.svc.SaveSources(sources); err != nil {
			ui.err("保存失败", err)
			return
		}
		ui.refresh()
	})
	configPanel := panel("源配置", container.NewVBox(
		rows,
		save,
		widget.NewSeparator(),
		field("类别", category),
		field("自定义 URL", addURL),
		add,
	))
	tabs := container.NewAppTabs(
		container.NewTabItem("下载状态", statusPanel),
		container.NewTabItem("源配置", configPanel),
	)
	return tabs
}

func humanBytes(value int64) string {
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

func (ui *App) rulesTestTab() fyne.CanvasObject {
	input := widget.NewEntry()
	input.SetText("www.google.com")
	result := widget.NewMultiLineEntry()
	result.SetMinRowsVisible(10)
	result.SetText("输入域名或 IP 后测试。")
	test := button("测试分流", widget.HighImportance, func() {
		check, err := ui.svc.TestNode()
		if err != nil {
			ui.err("测试失败", err)
			return
		}
		result.SetText(fmt.Sprintf("引擎：%s\n配置检查：%v\n\n%s", check.Engine, check.OK, check.Output))
	})
	compile := dataTable([]string{"#", "来源", "类型", "值", "动作"}, [][]string{
		{"01", "系统规则", "ip_cidr", "私有 IPv4 / IPv6", "直连"},
		{"02", "广告拦截", "rule_set", "adlist", "拦截"},
		{"03", "用户定义", "domain_suffix", "deepseek.com", "代理"},
		{"04", "mode", "rule_set", "gfwlist", "代理"},
		{"05", "未命中流量", "match", "all", "按模式"},
	})
	return container.NewVBox(
		panel("命中测试", container.NewVBox(field("URL / 域名 / IP", input), test, result)),
		panel("编译结果", compile),
	)
}

func sourceTone(status string) string {
	switch status {
	case "ready", "unchanged":
		return "direct"
	case "failed":
		return "block"
	default:
		return "mixed"
	}
}

func splitLines(value string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

func modeCardDescription(mode core.SplitMode) string {
	switch mode {
	case core.ModeSmart:
		return "GFW 与 gfwlist 走代理，其余直连"
	case core.ModeOverseas:
		return "中国域名/IP 直连，其余代理"
	case core.ModeTravel:
		return "中国域名/IP 代理，其余直连"
	case core.ModeGlobal:
		return "系统规则之外全部代理"
	default:
		return "系统规则之外全部直连"
	}
}
