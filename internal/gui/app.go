package gui

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"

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

type App struct {
	fyneApp fyne.App
	win     fyne.Window
	svc     svcapp.Backend
	status  svcapp.ServiceStatus
	current string

	headerTitle   *canvas.Text
	headerEyebrow *canvas.Text
	headerDesc    *widget.Label
	headerExtra   *fyne.Container
	scroll        *container.Scroll
	navButtons    map[string]*navItem

	titleHost     *fyne.Container
	customTitle   fyne.CanvasObject
	resizeOverlay *fyne.Container
	maxBtn        *widget.Button
	maximized     bool
	refreshing    atomic.Bool
}

var pageMeta = map[string]struct{ title, desc string }{
	"overview":    {"网络通路一切正常", "公司代理可达，节点通过验证，分流规则已生效。下一个连接会自动使用当前通路。"},
	"node":        {"导入、编辑并验证节点", "支持 trojan/vless/vmess/ss/hysteria2/tuic/socks/http；保存前执行引擎检查。"},
	"rules":       {"五模式、有序流程与用户策略", "模式固定、首个命中、用户策略分代理/直连/拦截三组；保存与应用分离。"},
	"dns":         {"DNS 由本机接管并按规则分流", "TUN 捕获 53/853；国内直连、海外走 Trojan、广告域名 DROP。"},
	"bridge":      {"自动识别网络，按模式应用策略", "公司 / 家庭 / 酒店 / 未知四种模式各自配置出口、DNS、门户与回退。"},
	"lan":         {"让 LAN 设备共享 Causeway 通路", "LAN 网关用策略路由把 br-lan 客户端送进 TUN；默认关闭、fail-open。"},
	"diagnostics": {"服务状态与运行记录", "守护进程统一管理系统服务与运行配置；失败保留现场。"},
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
	}
	defer backend.Close()
	ui.status = ui.svc.Status()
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

	daemon := panel("", container.NewVBox(
		container.NewHBox(statusDot(colorAccent), body("causeway · 本机配置")),
		muted("local IPC · "+ui.status.ConfigPath),
	))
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
	statusText := "本机配置已加载 · " + ui.status.Platform
	if versionText := ui.versionLabel(); versionText != "" {
		statusText += " · " + versionText
	}
	left := muted(statusText)
	hide := widget.NewButton("隐藏到托盘", func() { ui.hideToTray() })
	hide.Importance = widget.LowImportance
	right := container.NewHBox(muted("配置 "+ui.status.ConfigPath), hide)
	bar := container.NewBorder(nil, nil, left, right)
	bg := canvas.NewRectangle(colorPanel2)
	return container.NewStack(bg, container.NewPadded(bar))
}

func (ui *App) pageMetaFor(name string) (string, string) {
	meta, ok := pageMeta[name]
	if !ok {
		meta = pageMeta["overview"]
	}
	if name == "overview" && !ui.status.NodeConfigured {
		return "等待配置节点", "导入节点并应用后，Causeway 才能建立通路。"
	}
	return meta.title, meta.desc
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
	ui.headerExtra = container.NewHBox()
	return container.NewBorder(nil, nil, nil, ui.headerExtra, container.NewPadded(titleBox))
}

func (ui *App) buildPage() fyne.CanvasObject {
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
	return pageWidthBound(container.NewPadded(page))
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
	title, desc := ui.pageMetaFor(name)
	if ui.headerEyebrow != nil {
		ui.headerEyebrow.Text = strings.ToUpper(name)
		ui.headerEyebrow.Refresh()
	}
	if ui.headerTitle != nil {
		ui.headerTitle.Text = title
		ui.headerTitle.Refresh()
	}
	if ui.headerDesc != nil {
		ui.headerDesc.SetText(desc)
	}
	ui.scroll.Content = ui.buildPage()
	ui.scroll.Refresh()
	ui.refresh()
}

func (ui *App) refresh() {
	if ui.scroll == nil || !ui.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		status := ui.svc.Status()
		fyne.Do(func() {
			ui.refreshing.Store(false)
			ui.status = status
			if ui.scroll == nil {
				return
			}
			ui.scroll.Content = ui.buildPage()
			ui.scroll.Refresh()
			title, desc := ui.pageMetaFor(ui.current)
			if ui.headerTitle != nil {
				ui.headerTitle.Text = title
				ui.headerTitle.Refresh()
			}
			if ui.headerDesc != nil {
				ui.headerDesc.SetText(desc)
			}
			if ui.headerExtra != nil {
				ui.headerExtra.Objects = nil
				ui.headerExtra.Refresh()
			}
		})
	}()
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
