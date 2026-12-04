package gui

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	svcapp "github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
)

// App owns the window. Its fields are only touched on the Fyne event
// goroutine; backend calls run in background goroutines (see background).
type App struct {
	fyneApp fyne.App
	win     fyne.Window
	svc     svcapp.Backend
	status  svcapp.ServiceStatus
	current string

	headerTitle   *canvas.Text
	headerEyebrow *canvas.Text
	headerDesc    *widget.Label
	scroll        *container.Scroll
	navButtons    map[string]*navItem
	statusText    *widget.Label
	sideState     *fyne.Container

	titleHost     *fyne.Container
	customTitle   fyne.CanvasObject
	resizeOverlay *fyne.Container
	maxBtn        *widget.Button
	maximized     bool

	refreshing     bool
	refreshPending bool
	tabIndex       map[string]int
	sites          siteProbeState
	leak           *svcapp.LeakResult
	leakAt         time.Time
	leakBox        *fyne.Container
	sourcesUpdate  sourcesUpdateState
	bridgeMode     core.NetworkMode
}

var pageMeta = map[string]struct{ title, desc string }{
	"overview":    {"数据面运行中", "状态来自本机 causeway；连通性以「测试节点」和站点检测结果为准。"},
	"node":        {"导入、编辑并验证节点", "支持 trojan/vless/vmess/ss/hysteria2/tuic/socks/http；保存时校验格式与凭据，「保存并检查」再运行引擎检查。"},
	"rules":       {"五模式、有序流程与用户策略", "模式固定、首个命中、用户策略分代理/直连/拦截三组；保存与应用分离。"},
	"dns":         {"DNS 接管与防泄漏", "启用后由 TUN 接管系统 DNS：国内域名直连解析，海外域名经节点解析，广告域名拦截。"},
	"bridge":      {"自动识别网络，按模式应用策略", "公司 / 家庭 / 酒店 / 未知四种模式各自配置出口、DNS、门户与回退。"},
	"lan":         {"让 LAN 设备共享 Causeway 通路", "LAN 网关用策略路由把 br-lan 客户端送进 TUN；默认关闭、fail-open。"},
	"diagnostics": {"服务状态与运行记录", "查看系统服务状态与运行日志；重启服务会短暂中断网络。"},
}

func Run() error {
	prepareLinuxTitlebar()
	a := fyneapp.NewWithID("io.github.robinhoo1973.causeway")
	a.Settings().SetTheme(causewayTheme{})
	a.SetIcon(causewayIcon)
	win := a.NewWindow("Causeway — 网络通路控制台")
	win.SetIcon(causewayIcon)
	backend, err := svcapp.NewBackend()
	if err != nil {
		return err
	}
	ui := &App{
		fyneApp: a, win: win, svc: backend,
		navButtons: map[string]*navItem{},
		tabIndex:   map[string]int{},
	}
	defer backend.Close()
	ui.status = ui.svc.Status()
	ui.status.Normalize()
	if label := ui.versionLabel(); label != "" {
		win.SetTitle("Causeway — 网络通路控制台 · " + label)
	}
	ui.current = "overview"
	win.SetContent(ui.buildRoot())
	if runtime.GOOS != "linux" {
		// Windows and macOS keep their native window chrome; the Linux
		// client-side titlebar is not duplicated inside the content.
		ui.titleHost.Hide()
	}
	win.Resize(fyne.NewSize(1440, 900))
	win.CenterOnScreen()
	win.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		switch ev.Name {
		case fyne.Key1:
			ui.showPage("overview")
		case fyne.Key2:
			ui.showPage("node")
		case fyne.Key3:
			ui.showPage("rules")
		case fyne.Key4:
			ui.showPage("dns")
		case fyne.Key5:
			ui.showPage("bridge")
		case fyne.Key6:
			ui.showPage("lan")
		case fyne.Key7:
			ui.showPage("diagnostics")
		}
	})
	a.Lifecycle().SetOnStarted(func() { ui.tryCustomTitlebar() })
	ui.setupTray()
	win.ShowAndRun()
	return nil
}

func (ui *App) setupTray() {
	desk, ok := ui.fyneApp.(desktop.App)
	if !ok {
		return
	}
	show := fyne.NewMenuItem("显示主界面", func() {
		fyne.Do(func() { ui.restoreWindow() })
	})
	about := fyne.NewMenuItem("关于 Causeway", func() {
		fyne.Do(func() { ui.showAbout() })
	})
	help := fyne.NewMenuItem("帮助", func() {
		fyne.Do(func() { ui.showHelp() })
	})
	quit := fyne.NewMenuItem("退出 Causeway", func() {
		fyne.Do(func() { ui.fyneApp.Quit() })
	})
	quit.IsQuit = true
	desk.SetSystemTrayMenu(fyne.NewMenu("Causeway", show, about, help, fyne.NewMenuItemSeparator(), quit))
	desk.SetSystemTrayIcon(causewayIcon)
	desk.SetSystemTrayWindow(ui.win)
	ui.win.SetCloseIntercept(func() { ui.hideToTray() })
}

func (ui *App) hideToTray() {
	ui.win.Hide()
}

func (ui *App) showAbout() {
	ui.restoreWindow()
	dialog.ShowInformation("关于 Causeway",
		fmt.Sprintf("Causeway %s\n构建 %s\n\n嵌入式 sing-box %s\nGPL-3.0\n\nhttps://github.com/robinhoo1973/Causeway",
			firstNonEmpty(ui.status.Version, "unknown"),
			firstNonEmpty(ui.status.Build, "unknown"),
			firstNonEmpty(ui.status.EngineVersion, "sing-box")),
		ui.win)
}

func (ui *App) showHelp() {
	ui.restoreWindow()
	dialog.ShowInformation("Causeway 帮助",
		"关闭窗口会隐藏到系统托盘；\n从托盘菜单“显示主界面”恢复，\n“退出 Causeway”才真正退出。\n\n常用入口：\n1 总览  2 节点  3 分流  4 DNS  5 桥接  6 LAN  7 诊断\n\n文档：项目 README 与 docs/ 目录。\nhttps://github.com/robinhoo1973/Causeway",
		ui.win)
}

func (ui *App) restoreWindow() {
	ui.win.Show()
	windowRestore()
	if content := ui.win.Content(); content != nil {
		content.Refresh()
		ui.win.Canvas().Refresh(content)
	}
	ui.win.RequestFocus()
}

func (ui *App) buildRoot() fyne.CanvasObject {
	ui.customTitle = ui.buildCustomTitlebar()
	ui.titleHost = container.NewStack(ui.buildTitlebar())
	titlebar := ui.titleHost
	sidebar := ui.buildSidebar()
	statusbar := ui.buildStatusbar()
	ui.scroll = container.NewVScroll(ui.buildPage())
	header := ui.buildHeader()
	main := container.NewBorder(header, nil, nil, nil, ui.scroll)
	body := container.NewBorder(titlebar, statusbar, sidebar, nil, main)
	ui.resizeOverlay = newResizeOverlay(ui)
	ui.resizeOverlay.Hide()
	return container.NewStack(body, ui.resizeOverlay)
}

func (ui *App) buildTitlebar() fyne.CanvasObject {
	icon := logoImage(28)
	name := canvas.NewText("Causeway", colorText)
	name.TextSize = 15
	name.TextStyle = fyne.TextStyle{Bold: true}
	name.FontSource = cjkFont
	subtitle := muted("网络通路控制台")
	headerBox := container.NewVBox(name, subtitle)
	if versionText := ui.versionLabel(); versionText != "" {
		headerBox.Add(muted(versionText))
	}
	left := container.NewHBox(icon, headerBox)
	adminLabel := "用户模式"
	if platform.IsElevated() {
		adminLabel = "管理员模式"
	}
	engine := firstNonEmpty(ui.status.Engine, "sing-box")
	chips := container.NewHBox(
		chip(engine, "direct"),
		chip(ui.status.NetworkMode.Label(), "direct"),
		chip(adminLabel, "direct"),
	)
	fullscreen := widget.NewButton("□", func() {
		ui.win.SetFullScreen(!ui.win.FullScreen())
	})
	fullscreen.Importance = widget.LowImportance
	closeBtn := widget.NewButton("✕", func() { ui.hideToTray() })
	closeBtn.Importance = widget.LowImportance
	right := container.NewHBox(chips, fullscreen, closeBtn)
	bar := container.NewBorder(nil, nil, left, right)
	bg := canvas.NewRectangle(colorPanel2)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	return container.NewStack(bg, container.NewPadded(bar))
}

func (ui *App) buildSidebar() fyne.CanvasObject {
	brand := canvas.NewText("Causeway", colorText)
	brand.TextSize = 21
	brand.TextStyle = fyne.TextStyle{Bold: true}
	brand.FontSource = cjkFont
	subtitle := canvas.NewText("网络通路控制台", colorMuted)
	subtitle.TextSize = 11
	subtitle.FontSource = cjkFont
	section := canvas.NewText("本机设备", colorFaint)
	section.TextSize = 11
	section.TextStyle = fyne.TextStyle{Bold: true}
	section.FontSource = cjkFont
	host := canvas.NewText("localhost · "+ui.status.Platform, colorMuted)
	host.TextSize = 12
	host.FontSource = cjkFont
	brandBlock := container.NewHBox(logoImage(36), container.NewVBox(brand, subtitle))
	header := container.NewBorder(nil, nil,
		hSpace(18), hSpace(18),
		container.NewVBox(brandBlock, vSpace(14), section, host),
	)

	items := []struct {
		key, label string
		icon       fyne.Resource
	}{
		{"overview", "总览", theme.HomeIcon()},
		{"node", "节点配置", theme.ComputerIcon()},
		{"rules", "分流规则", theme.ListIcon()},
		{"dns", "DNS 接管", theme.SearchIcon()},
		{"bridge", "网络桥接", theme.SettingsIcon()},
		{"lan", "LAN 网关", theme.StorageIcon()},
		{"diagnostics", "诊断日志", theme.InfoIcon()},
	}
	nav := container.NewVBox(vSpace(8))
	for _, item := range items {
		key := item.key
		entry := newNavItem(item.label, item.icon, func() { ui.showPage(key) })
		entry.SetSelected(key == ui.current)
		ui.navButtons[key] = entry
		nav.Add(entry)
	}

	ui.sideState = container.NewVBox()
	ui.renderSideState()
	daemon := panel("", ui.sideState)
	footer := container.NewBorder(nil, vSpace(12), hSpace(18), hSpace(18), daemon)

	side := container.NewBorder(
		container.NewVBox(vSpace(14), header, vSpace(14), widget.NewSeparator()),
		footer,
		nil, nil,
		nav,
	)
	bg := canvas.NewRectangle(colorBackground)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	return container.NewStack(bg, side)
}
func (ui *App) versionLabel() string {
	if ui.status.Version == "" {
		return ""
	}
	if ui.status.Build == "" {
		return "v" + ui.status.Version
	}
	return fmt.Sprintf("v%s · build %s", ui.status.Version, ui.status.Build)
}

func (ui *App) buildStatusbar() fyne.CanvasObject {
	ui.statusText = muted(ui.statusbarText())
	hide := widget.NewButton("隐藏到托盘", func() { ui.hideToTray() })
	hide.Importance = widget.LowImportance
	bar := container.NewBorder(nil, nil, ui.statusText, hide)
	bg := canvas.NewRectangle(colorPanel2)
	return container.NewStack(bg, container.NewPadded(bar))
}

func (ui *App) statusbarText() string {
	state := "本机配置已加载"
	switch {
	case ui.status.BackendError != "":
		state = "特权后端不可用"
	case ui.status.LastError != "":
		state = "配置文件不可读 · 只读"
	}
	text := state + " · " + firstNonEmpty(ui.status.Platform, runtime.GOOS)
	if versionText := ui.versionLabel(); versionText != "" {
		text += " · " + versionText
	}
	return text
}

func (ui *App) pageMetaFor(name string) (string, string) {
	meta, ok := pageMeta[name]
	if !ok {
		name, meta = "overview", pageMeta["overview"]
	}
	if name != "overview" {
		return meta.title, meta.desc
	}
	switch status := ui.status; {
	case status.BackendError != "":
		return "特权后端不可用", "无法读取或修改本机配置；请从托盘退出后重新启动 Causeway 并完成管理员授权。"
	case status.LastError != "":
		return "配置文件损坏，已停止写入", "页面显示最后一次可用的配置；修复或恢复 config.json 之前不会写入或应用。"
	case !status.NodeConfigured:
		return "等待配置节点", "导入节点并应用后，Causeway 才能建立通路。"
	case !dataPlaneRunning(status):
		return "数据面未运行", "已保存的配置需要「应用变更」并启动 causeway.service 后才会生效。"
	}
	return meta.title, meta.desc
}

// dataPlaneRunning reports whether causeway.service (systemd unit or the
// managed dataplane process on Windows/macOS) is up.
func dataPlaneRunning(status svcapp.ServiceStatus) bool {
	for _, service := range status.Services {
		if service.Name == "causeway.service" {
			return service.OK
		}
	}
	return false
}

func (ui *App) buildHeader() fyne.CanvasObject {
	title, desc := ui.pageMetaFor(ui.current)
	ui.headerEyebrow = canvas.NewText(strings.ToUpper(ui.current), colorFaint)
	ui.headerEyebrow.TextSize = 10
	ui.headerEyebrow.FontSource = cjkFont
	eyebrow := ui.headerEyebrow
	ui.headerTitle = canvas.NewText(title, colorText)
	ui.headerTitle.TextSize = 24
	ui.headerTitle.TextStyle = fyne.TextStyle{Bold: true}
	ui.headerTitle.FontSource = cjkFont
	ui.headerDesc = widget.NewLabel(desc)
	ui.headerDesc.Wrapping = fyne.TextWrapWord
	ui.headerDesc.Importance = widget.LowImportance
	titleBox := container.NewVBox(eyebrow, ui.headerTitle, ui.headerDesc)
	return container.NewPadded(titleBox)
}

func (ui *App) buildPage() fyne.CanvasObject {
	if ui.status.BackendError != "" {
		// The status is empty; editors built from it would save blank config.
		return pageWidthBound(container.NewPadded(ui.backendErrorPanel()))
	}
	var page fyne.CanvasObject
	switch ui.current {
	case "node":
		page = ui.pageNode()
	case "rules":
		page = ui.pageRules()
	case "dns":
		page = ui.pageDNS()
	case "bridge":
		page = ui.pageBridge()
	case "lan":
		page = ui.pageLAN()
	case "diagnostics":
		page = ui.pageDiagnostics()
	default:
		page = ui.pageOverview()
	}
	if ui.status.LastError != "" {
		page = container.NewVBox(ui.configErrorBanner(), page)
	}
	return pageWidthBound(container.NewPadded(page))
}

func (ui *App) backendErrorPanel() fyne.CanvasObject {
	retry := button("重新读取状态", widget.MediumImportance, nil)
	retry.OnTapped = func() { ui.recheck(retry) }
	return panel("特权后端不可用", container.NewVBox(
		container.NewHBox(statusDot(colorRed), subheading("无法连接本机 causeway 后端")),
		wrappedBody(ui.status.BackendError),
		wrappedMuted("为避免保存空白配置，所有页面已停用。授权被取消或后端进程已退出时，请退出后重新启动 Causeway 并完成管理员授权。"),
		container.NewHBox(retry, button("退出 Causeway", widget.HighImportance, func() { ui.fyneApp.Quit() })),
	))
}

func (ui *App) configErrorBanner() fyne.CanvasObject {
	retry := button("重新读取", widget.MediumImportance, nil)
	retry.OnTapped = func() { ui.recheck(retry) }
	return panel("", container.NewVBox(
		container.NewHBox(statusDot(colorAmber), subheading("配置文件不可读，已拒绝写入与应用")),
		wrappedBody(ui.status.LastError),
		wrappedMuted("页面显示最后一次可用的配置。修复 "+firstNonEmpty(ui.status.ConfigPath, "config.json")+" 或从备份恢复后点击「重新读取」。"),
		retry,
	))
}

// pageWidthBound keeps a wide page from resizing the desktop window. The
// window stays at its chosen size and the vertical scroll owns the height.
type pageWidthBoundLayout struct{}

func pageWidthBound(page fyne.CanvasObject) fyne.CanvasObject {
	return container.New(&pageWidthBoundLayout{}, page)
}

func (pageWidthBoundLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	height := float32(0)
	for _, object := range objects {
		if min := object.MinSize(); min.Height > height {
			height = min.Height
		}
	}
	return fyne.NewSize(1, height)
}

func (pageWidthBoundLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, object := range objects {
		object.Resize(fyne.NewSize(size.Width, object.MinSize().Height))
	}
}

func (ui *App) showPage(name string) {
	ui.current = name
	for key, btn := range ui.navButtons {
		btn.SetSelected(key == name)
	}
	if ui.scroll != nil {
		ui.scroll.Offset = fyne.Position{}
	}
	ui.rebuild()
	ui.refresh()
}

// rebuild renders the current page from ui.status, keeping the scroll
// position and the selected tabs.
func (ui *App) rebuild() {
	if ui.scroll == nil {
		return
	}
	offset := ui.scroll.Offset
	ui.scroll.Content = ui.buildPage()
	ui.scroll.Refresh()
	if limit := ui.scroll.Content.MinSize().Height - ui.scroll.Size().Height; offset.Y > limit {
		offset.Y = max(limit, 0)
	}
	ui.scroll.ScrollToOffset(fyne.NewPos(0, offset.Y))
	title, desc := ui.pageMetaFor(ui.current)
	if ui.headerEyebrow != nil {
		ui.headerEyebrow.Text = strings.ToUpper(ui.current)
		ui.headerEyebrow.Refresh()
	}
	if ui.headerTitle != nil {
		ui.headerTitle.Text = title
		ui.headerTitle.Refresh()
	}
	if ui.headerDesc != nil {
		ui.headerDesc.SetText(desc)
	}
	if ui.statusText != nil {
		ui.statusText.SetText(ui.statusbarText())
	}
	ui.renderSideState()
}

// renderSideState keeps the sidebar service card in step with the status.
func (ui *App) renderSideState() {
	if ui.sideState == nil {
		return
	}
	dot, text := colorAccent, "causeway 数据面运行中"
	switch {
	case ui.status.BackendError != "":
		dot, text = colorRed, "特权后端不可用"
	case ui.status.LastError != "":
		dot, text = colorAmber, "配置文件只读"
	case !dataPlaneRunning(ui.status):
		dot, text = colorAmber, "causeway 数据面未运行"
	}
	ui.sideState.Objects = []fyne.CanvasObject{
		container.NewHBox(statusDot(dot), body(text)),
		muted("配置 " + firstNonEmpty(ui.status.ConfigPath, "—")),
	}
	ui.sideState.Refresh()
}

// setStatus stores a fresh status and rebuilds the page when it changed (or
// when forced), so unsaved input survives refreshes that bring nothing new.
func (ui *App) setStatus(status svcapp.ServiceStatus, force bool) {
	status.Normalize()
	changed := !reflect.DeepEqual(status, ui.status)
	ui.status = status
	if changed || force {
		ui.rebuild()
	}
}

// refresh re-reads the status in the background. A request made while one
// is in flight runs once more afterwards, so a read after a save is never lost.
func (ui *App) refresh() {
	if ui.scroll == nil {
		return
	}
	if ui.refreshing {
		ui.refreshPending = true
		return
	}
	ui.refreshing = true
	spawn(func() {
		status := ui.svc.Status()
		fyne.Do(func() {
			ui.refreshing = false
			ui.setStatus(status, false)
			if ui.refreshPending {
				ui.refreshPending = false
				ui.refresh()
			}
		})
	})
}

// recheck re-reads the status for an explicit reload button and always
// rebuilds, so the user sees the result even when nothing changed.
func (ui *App) recheck(btn *widget.Button) {
	ui.background(btn, func() func() {
		status := ui.svc.Status()
		return func() { ui.setStatus(status, true) }
	})
}

// reload discards unsaved edits on the current page.
func (ui *App) reload() {
	ui.rebuild()
	ui.refresh()
}

// spawn starts background work; tests replace it to wait for completion.
var spawn = func(work func()) { go work() }

// background runs work off the Fyne event goroutine so that slow privileged
// calls never freeze the window. btn (optional) shows a busy label and is
// disabled until the returned finish func has run on the event goroutine.
// Read widget values before calling background: work must not touch widgets
// or ui.status.
func (ui *App) background(btn *widget.Button, work func() func()) {
	label := ""
	if btn != nil {
		if btn.Disabled() {
			return
		}
		label = btn.Text
		btn.SetText("处理中…")
		btn.Disable()
	}
	spawn(func() {
		finish := work()
		fyne.Do(func() {
			if btn != nil {
				btn.SetText(label)
				btn.Enable()
			}
			if finish != nil {
				finish()
			}
		})
	})
}

// confirm asks before actions that interrupt traffic or change system state.
func (ui *App) confirm(title, message, action string, run func()) {
	d := dialog.NewConfirm(title, message, func(ok bool) {
		if ok {
			run()
		}
	}, ui.win)
	d.SetConfirmText(action)
	d.SetDismissText("取消")
	d.Show()
}

// applyButton builds the runtime config and restarts the data plane.
func (ui *App) applyButton(text string, importance widget.Importance) *widget.Button {
	btn := button(text, importance, nil)
	btn.OnTapped = func() {
		ui.background(btn, func() func() {
			result, err := ui.svc.Apply()
			return func() {
				ui.invalidatePathResults()
				ui.refresh()
				if err != nil {
					ui.err("应用失败", err)
					return
				}
				ui.info("已应用", result.Message)
			}
		})
	}
	return btn
}

// tabs keeps the selected tab of a page across rebuilds.
func (ui *App) tabs(key string, items ...*container.TabItem) *container.AppTabs {
	tabs := container.NewAppTabs(items...)
	if index := ui.tabIndex[key]; index > 0 && index < len(items) {
		tabs.SelectIndex(index)
	}
	tabs.OnSelected = func(*container.TabItem) { ui.tabIndex[key] = tabs.SelectedIndex() }
	return tabs
}

func (ui *App) info(title, message string) {
	dialog.ShowInformation(title, message, ui.win)
}

func (ui *App) err(title string, err error) {
	if err == nil {
		return
	}
	dialog.ShowError(fmt.Errorf("%s: %w", title, err), ui.win)
}

func (ui *App) showOutput(title, text string) {
	entry := widget.NewMultiLineEntry()
	entry.SetText(text)
	entry.Wrapping = fyne.TextWrapWord
	entry.Disable()
	scroll := container.NewVScroll(entry)
	scroll.SetMinSize(fyne.NewSize(720, 360))
	dialog.NewCustom(title, "关闭", scroll, ui.win).Show()
}

func labelValue(value string) fyne.CanvasObject {
	label := widget.NewLabel(value)
	label.Wrapping = fyne.TextWrapWord
	return label
}

func modeSelect(current core.SplitMode, onChange func(core.SplitMode)) *widget.Select {
	labels := make([]string, 0, len(core.SplitModes))
	for _, mode := range core.SplitModes {
		labels = append(labels, mode.Label())
	}
	sel := widget.NewSelect(labels, nil)
	sel.SetSelected(current.Label())
	sel.OnChanged = func(value string) {
		for _, mode := range core.SplitModes {
			if mode.Label() == value {
				onChange(mode)
				return
			}
		}
	}
	return sel
}
