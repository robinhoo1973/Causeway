package gui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageRules() fyne.CanvasObject {
	split := ui.status.Split
	pendingAtBuild := slices.Contains(ui.status.Pending, "split")
	pageGen := ui.pageGen
	stop := button("停止分流", widget.DangerImportance, nil)
	stop.OnTapped = func() {
		ui.confirm("停止分流", "将停止 causeway.service：本机流量不再经过节点和分流规则，系统 DNS 由停止流程恢复。确定停止？", "停止", func() {
			ui.background(stop, func() func() {
				err := ui.svc.StopService()
				return func() {
					ui.invalidatePathResults()
					ui.refresh()
					if err != nil {
						ui.err("停止失败", err)
						return
					}
					ui.info("已停止", "causeway.service 已停止。")
				}
			})
		})
	}
	applyBar := container.NewHBox(ui.applyButton("应用变更", widget.HighImportance), stop)

	tabs := ui.tabs("rules",
		container.NewTabItem("执行流程", ui.rulesFlowTab(split.Mode)),
		container.NewTabItem("用户策略", ui.rulesPolicyTab(split.Policy)),
		container.NewTabItem("规则数据源", ui.rulesSourcesTab()),
		container.NewTabItem("配置检查", ui.rulesCheckTab()),
	)
	modeCards := container.NewGridWithColumns(5)
	modeButtons := make(map[core.SplitMode]*widget.Button, len(core.SplitModes))
	for _, mode := range core.SplitModes {
		mode := mode
		btn := button(mode.Label(), widget.MediumImportance, nil)
		btn.OnTapped = func() {
			ui.background(btn, func() func() {
				// SetSplitMode writes only the mode, so a mere mode switch
				// cannot write back a stale copy of the policy lists.
				err := ui.svc.SetSplitMode(mode)
				return func() {
					if err != nil {
						ui.err("保存模式失败", err)
						return
					}
					if ui.current != "rules" || ui.pageGen != pageGen {
						// The user left (or the page was rebuilt) while the
						// save was in flight; do not latch page-local state
						// onto a page instance that is no longer mounted.
						ui.refresh()
						return
					}
					// Update in place instead of refreshing the page: a
					// rebuild would discard unsaved text in the policy tab.
					ui.holdPage = true
					savedMode := mode
					ui.localSplitMode = &savedMode
					ui.status.Split.Mode = mode
					switch {
					case mode != split.Mode:
						ui.markPending("split")
					case !pendingAtBuild:
						// Back on the mode the running config already uses;
						// drop only the synthetic pending entry this page
						// added, not unrelated pending sections.
						ui.status.Pending = slices.DeleteFunc(ui.status.Pending, func(section string) bool {
							return section == "split"
						})
					}
					ui.refreshChrome()
					for key, item := range modeButtons {
						if key == mode {
							item.Importance = widget.HighImportance
						} else {
							item.Importance = widget.MediumImportance
						}
						item.Refresh()
					}
					if len(tabs.Items) > 0 {
						tabs.SetContent(0, ui.rulesFlowTab(mode))
					}
				}
			})
		}
		if mode == split.Mode {
			btn.Importance = widget.HighImportance
		}
		modeButtons[mode] = btn
		modeCards.Add(panel("", container.NewVBox(
			btn,
			wrappedMuted(modeCardDescription(mode)),
		)))
	}
	return container.New(layout.NewCustomPaddedVBoxLayout(16),
		panel("分流模式", container.NewVBox(
			modeCards,
			wrappedMuted("点击模式会立即保存；点击「应用变更」后数据面才使用新模式。"),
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
		panel("执行流程 · "+mode.Label(), weightedTable([]tableColumn{{title: "动作", weight: 1}, {title: "名称", weight: 1.5}, {title: "说明", weight: 3}, {title: "状态", weight: 1}}, data)),
		wrappedMuted("顺序自上而下，首个命中生效；规则集未就绪时对应行不参与匹配。拦截由数据面执行 DROP。"),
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
	}{
		{core.ActionProxy, "代理"},
		{core.ActionDirect, "直连"},
		{core.ActionBlock, "拦截"},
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
	for _, ed := range editors {
		ui.watch("rules.policy", ed.domains, ed.ips)
	}
	save := button("保存用户策略", widget.HighImportance, nil)
	save.OnTapped = func() {
		split := cloneSplit(ui.status.Split)
		for _, ed := range editors {
			split.Policy.Domains[ed.action] = splitLines(ed.domains.Text)
			split.Policy.IPs[ed.action] = splitLines(ed.ips.Text)
		}
		policyRev := ui.dirtyRevision("rules.policy")
		ui.background(save, func() func() {
			err := ui.svc.SaveSplit(split)
			return func() {
				if err != nil {
					ui.err("保存策略失败", err)
					return
				}
				ui.clearDirtyIf("rules.policy", policyRev)
				ui.info("已保存", "用户策略已写入配置；点击「应用变更」后生效。")
				ui.refresh()
			}
		})
	}
	return container.NewVBox(
		panel("动作组编辑", container.NewVBox(
			wrappedMuted("同一规则只属于一个动作组；旧版强制清单归入代理，绕过清单归入直连。"),
			sections,
			container.NewHBox(save),
		)),
	)
}

func (ui *App) rulesSourcesTab() fyne.CanvasObject {
	sources := cloneSources(ui.status.Sources)
	rows := [][]string{}
	for _, source := range sources.Sources {
		rows = append(rows, []string{
			source.Category.Label(), source.Name, source.Format,
			strconv.FormatInt(source.Count, 10), humanBytes(source.Size),
			core.SourceStatusLabel(source.Status),
		})
	}
	if len(rows) == 0 {
		rows = [][]string{{"提示", "没有数据源", "", "", "", ""}}
	}
	ready := muted(strconv.Itoa(sources.Ready()) + "/" + strconv.Itoa(sources.Total()) + " 就绪")
	update := button("更新全部", widget.HighImportance, nil)
	ui.sourcesUpdate.button = update
	ui.sourcesUpdate.progress = container.NewGridWrap(fyne.NewSize(160, 8), widget.NewProgressBarInfinite())
	ui.sourcesUpdate.status = wrappedMuted("")
	ui.renderSourcesUpdate()
	update.OnTapped = func() {
		if ui.sourcesUpdate.busy {
			return
		}
		ui.sourcesUpdate.busy = true
		ui.renderSourcesUpdate()
		spawn(func() {
			message, err := ui.svc.RefreshSources()
			fyne.Do(func() {
				ui.sourcesUpdate.busy = false
				ui.sourcesUpdate.message = message
				ui.renderSourcesUpdate()
				ui.refresh()
				if err != nil {
					ui.err("数据源更新未全部成功", err)
				}
			})
		})
	}
	updateTime := entry(firstNonEmpty(sources.UpdateTime, "04:00"))
	autoUpdate := checkbox("自动更新（定时任务尚未实现）", sources.Auto)
	autoUpdate.Disable()
	var collectSources func() core.SourceConfig
	saveSchedule := button("保存更新计划", widget.MediumImportance, nil)
	saveSchedule.OnTapped = func() {
		ui.saveSources(saveSchedule, collectSources(), "数据源更新计划已写入。")
	}
	statusPanel := panel("下载状态", container.NewVBox(
		container.NewHBox(update, ui.sourcesUpdate.progress, ready),
		ui.sourcesUpdate.status,
		weightedTable([]tableColumn{{title: "类别", weight: 1}, {title: "数据源", weight: 2.4}, {title: "格式", weight: 0.8}, {title: "条目", weight: 0.8, align: fyne.TextAlignTrailing}, {title: "大小", weight: 0.9, align: fyne.TextAlignTrailing}, {title: "状态", weight: 0.9}}, rows),
		widget.NewSeparator(),
		container.NewGridWithColumns(2,
			field("更新时间", updateTime),
			autoUpdate,
		),
		container.NewHBox(saveSchedule),
	))

	editorsBox := container.NewVBox()
	type sourceEditor struct {
		source          core.Source
		originalURL     string
		originalEnabled bool
		url             *widget.Entry
		on              *widget.Check
	}
	var editors []sourceEditor
	for _, source := range sources.Sources {
		urlEntry := widget.NewEntry()
		urlEntry.SetText(source.URL)
		check := widget.NewCheck(source.Category.Label(), nil)
		check.SetChecked(source.Enabled)
		row := container.NewBorder(nil, nil, check,
			chip(core.SourceStatusLabel(source.Status), sourceTone(source.Status)), urlEntry)
		editorsBox.Add(panel(source.Name, container.NewVBox(row, muted(source.Format))))
		editors = append(editors, sourceEditor{
			source: source, originalURL: source.URL, originalEnabled: source.Enabled,
			url: urlEntry, on: check,
		})
	}
	// Every save on this page collects the current editors first; using the
	// page-open copy would silently drop URL/enable edits.
	ui.watch("rules.sources", updateTime, autoUpdate)
	for _, ed := range editors {
		ui.watch("rules.sources", ed.url, ed.on)
	}
	collectSources = func() core.SourceConfig {
		// Rebase on the latest saved sources and overlay only rows the user
		// actually edited, so an external edit to another row (web console or
		// CLI) is not reverted by this page's snapshot.
		base := ui.status.Sources
		if len(base.Sources) == 0 && len(sources.Sources) > 0 {
			// Never turn a transient empty status into a config that drops
			// every source the page is still showing.
			base = sources
		}
		next := cloneSources(base)
		for _, ed := range editors {
			value := strings.TrimSpace(ed.url.Text)
			urlChanged := value != ed.originalURL
			enabledChanged := ed.on.Checked != ed.originalEnabled
			if !urlChanged && !enabledChanged {
				continue
			}
			index := slices.IndexFunc(next.Sources, func(item core.Source) bool {
				return item.Category == ed.source.Category && item.Name == ed.source.Name
			})
			if index < 0 {
				index = slices.IndexFunc(next.Sources, func(item core.Source) bool {
					return item.Category == ed.source.Category && item.URL == ed.originalURL
				})
			}
			replacement := ed.source
			if index >= 0 {
				// Start from the latest row so the field the user did not
				// edit keeps an external change.
				replacement = next.Sources[index]
			}
			if urlChanged {
				replacement.URL = value
			}
			if enabledChanged {
				replacement.Enabled = ed.on.Checked
			}
			if index >= 0 {
				next.Sources[index] = replacement
			} else {
				next.Sources = append(next.Sources, replacement)
			}
		}
		// The schedule fields live in the other tab; write them only when
		// actually edited for the same reason.
		if strings.TrimSpace(updateTime.Text) != firstNonEmpty(sources.UpdateTime, "04:00") ||
			autoUpdate.Checked != sources.Auto {
			next.UpdateTime = strings.TrimSpace(updateTime.Text)
			next.Auto = autoUpdate.Checked
		}
		return next
	}
	save := button("保存数据源", widget.HighImportance, nil)
	save.OnTapped = func() {
		ui.saveSources(save, collectSources(), "数据源配置已保存。")
	}
	addURL := widget.NewEntry()
	addURL.SetPlaceHolder("https://example.com/rules.txt")
	categoryLabels := []string{}
	for _, item := range core.SourceCategories {
		categoryLabels = append(categoryLabels, item.Label())
	}
	category := widget.NewSelect(categoryLabels, nil)
	category.SetSelected(core.SourceChnlist.Label())
	add := button("添加 URL", widget.MediumImportance, nil)
	add.OnTapped = func() {
		value := strings.TrimSpace(addURL.Text)
		if _, ok := core.NormalizeURL(value); !ok {
			ui.err("添加失败", fmt.Errorf("必须是 HTTPS URL"))
			return
		}
		next := collectSources()
		for _, item := range core.SourceCategories {
			if item.Label() == category.Selected {
				next.Sources = append(next.Sources, core.Source{
					Category: item, Name: value, URL: value, Enabled: true, Status: "未下载",
				})
				break
			}
		}
		ui.saveSources(add, next, "已添加数据源；点击「更新全部」下载。")
	}
	configPanel := panel("源配置", container.NewVBox(
		editorsBox,
		container.NewHBox(save),
		widget.NewSeparator(),
		field("类别", category),
		field("自定义 URL", addURL),
		container.NewHBox(add),
	))
	return ui.tabs("rules.sources",
		container.NewTabItem("下载状态", statusPanel),
		container.NewTabItem("源配置", configPanel),
	)
}

// sourcesUpdateState outlives page rebuilds: an update can finish after the
// page that started it was replaced, so the widgets of the page built last
// are registered here and repainted on completion.
type sourcesUpdateState struct {
	busy     bool
	message  string
	button   *widget.Button
	progress *fyne.Container
	status   *widget.Label
}

func (ui *App) renderSourcesUpdate() {
	state := &ui.sourcesUpdate
	if state.button == nil {
		return
	}
	if state.busy {
		state.button.Disable()
		state.button.SetText("更新中…")
		state.progress.Show()
		state.status.SetText("正在下载并编译数据源，可能需要几分钟；可以切换到其他页面。")
		return
	}
	state.button.Enable()
	state.button.SetText("更新全部")
	state.progress.Hide()
	state.status.SetText(firstNonEmpty(state.message, "同类多个 URL 会合并去重；内容未变化时不重写规则；某个来源失败时保留上一次的规则。"))
}

func (ui *App) saveSources(btn *widget.Button, sources core.SourceConfig, message string) {
	sourcesRev := ui.dirtyRevision("rules.sources")
	ui.background(btn, func() func() {
		err := ui.svc.SaveSources(sources)
		return func() {
			if err != nil {
				ui.err("保存数据源失败", err)
				return
			}
			ui.clearDirtyIf("rules.sources", sourcesRev)
			ui.info("已保存", message)
			ui.refresh()
		}
	})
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

func (ui *App) rulesCheckTab() fyne.CanvasObject {
	return panel("配置检查", container.NewVBox(
		wrappedBody("用当前保存的模式、用户策略和已就绪的规则集生成运行配置，并由内嵌引擎检查能否加载。"),
		wrappedMuted("当前版本不提供按单个域名或 IP 的命中测试；规则顺序见「执行流程」。"),
		ui.checkNodeButton("运行配置检查", widget.HighImportance),
	))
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

// cloneSplit deep-copies the policy maps so edits never touch ui.status,
// whose maps may also be read by a concurrent backend call.
func cloneSplit(split core.SplitConfig) core.SplitConfig {
	split.Policy.Domains = cloneActionMap(split.Policy.Domains)
	split.Policy.IPs = cloneActionMap(split.Policy.IPs)
	split.Policy.RuleSets = cloneActionMap(split.Policy.RuleSets)
	return split
}

func cloneActionMap(in map[core.Action][]string) map[core.Action][]string {
	out := make(map[core.Action][]string, len(in))
	for key, values := range in {
		out[key] = append([]string(nil), values...)
	}
	return out
}

func cloneSources(sources core.SourceConfig) core.SourceConfig {
	sources.Sources = append([]core.Source(nil), sources.Sources...)
	return sources
}
