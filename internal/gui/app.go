package gui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	svcapp "github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

type App struct {
	fyneApp fyne.App
	win     fyne.Window
	svc     *svcapp.Service
	status  svcapp.ServiceStatus
	current string

	headerTitle *canvas.Text
	headerDesc  *widget.Label
	headerExtra *fyne.Container
	scroll      *container.Scroll
	navButtons  map[string]*widget.Button
}

var pageMeta = map[string]struct{ title, desc string }{
	"overview":    {"网络通路一切正常", "公司代理可达，节点通过验证，分流规则已生效。下一个连接会自动使用当前通路。"},
	"node":        {"导入、编辑并验证节点", "链接与密码只在本机处理；保存前会执行引擎配置检查。"},
	"rules":       {"五模式、有序流程与用户策略", "模式固定、首个命中、用户策略分代理/直连/拦截三组；保存与应用分离。"},
	"dns":         {"DNS 由本机接管并按规则分流", "TUN 捕获 53/853；国内直连、海外走 Trojan、广告域名 DROP。"},
	"bridge":      {"自动识别网络，按模式应用策略", "公司 / 家庭 / 酒店 / 未知四种模式各自配置出口、DNS、门户与回退。"},
	"diagnostics": {"服务状态与运行记录", "守护进程统一管理系统服务与运行配置；失败保留现场。"},
}

func Run() error {
	a := fyneapp.NewWithID("io.github.robinhoo1973.causeway")
	a.Settings().SetTheme(causewayTheme{})
	win := a.NewWindow("Causeway — 网络通路控制台")
	ui := &App{
		fyneApp: a, win: win, svc: svcapp.New(),
		navButtons: map[string]*widget.Button{},
	}
	ui.status = ui.svc.Status()
	ui.current = "overview"
	win.SetContent(ui.buildRoot())
	win.Resize(fyne.NewSize(1440, 900))
	win.ShowAndRun()
	return nil
}

func (ui *App) buildRoot() fyne.CanvasObject {
	titlebar := ui.buildTitlebar()
	sidebar := ui.buildSidebar()
	statusbar := ui.buildStatusbar()
	ui.scroll = container.NewVScroll(ui.buildPage())
	header := ui.buildHeader()
	main := container.NewBorder(header, nil, nil, nil, ui.scroll)
	body := container.NewBorder(titlebar, statusbar, sidebar, nil, main)
	return body
}

func (ui *App) buildTitlebar() fyne.CanvasObject {
	logo := canvas.NewText("CAUSEWAY", colorAccent)
	logo.TextSize = 15
	logo.TextStyle = fyne.TextStyle{Bold: true}
	logo.FontSource = cjkFont
	subtitle := muted("网络通路控制台 · Go / Fyne")
	left := container.NewHBox(logo, subtitle)
	admin := chip("管理员模式", "direct")
	title := canvas.NewText("Causeway — 网络通路控制台", colorMuted)
	title.TextSize = 12
	title.FontSource = cjkFont
	center := container.NewCenter(title)
	bar := container.NewBorder(nil, nil, left, admin, center)
	bg := canvas.NewRectangle(colorPanel2)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	return container.NewStack(bg, container.NewPadded(bar))
}

func (ui *App) buildSidebar() fyne.CanvasObject {
	brand := canvas.NewText("Causeway", colorText)
	brand.TextSize = 18
	brand.TextStyle = fyne.TextStyle{Bold: true}
	brand.FontSource = cjkFont
	workspace := container.NewVBox(
		muted("本机设备"),
		muted("localhost · "+ui.status.Platform),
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
		{"diagnostics", "诊断日志", theme.InfoIcon()},
	}
	nav := container.NewVBox()
	nav.Add(container.NewGridWrap(fyne.NewSize(220, 1), widget.NewLabel("")))
	for _, item := range items {
		key := item.key
		btn := widget.NewButtonWithIcon(item.label, item.icon, func() { ui.showPage(key) })
		btn.Importance = widget.LowImportance
		ui.navButtons[key] = btn
		nav.Add(container.NewGridWrap(fyne.NewSize(220, 38), btn))
	}
	daemon := panel("", container.NewVBox(
		container.NewHBox(statusDot(colorAccent), body("causewayd")),
		muted("local IPC · "+ui.status.ConfigPath),
	))
	side := container.NewVBox(
		container.NewPadded(container.NewVBox(brand, workspace)),
		widget.NewSeparator(),
		container.NewPadded(nav),
	)
	side.Add(container.NewGridWrap(fyne.NewSize(220, 1), widget.NewLabel("")))
	side.Add(daemon)
	bg := canvas.NewRectangle(colorBackground)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	return container.NewStack(bg, container.NewPadded(side))
}

func (ui *App) buildStatusbar() fyne.CanvasObject {
	left := muted("causewayd 已连接 · " + ui.status.Platform)
	right := muted("配置 " + ui.status.ConfigPath)
	bar := container.NewBorder(nil, nil, left, right)
	bg := canvas.NewRectangle(colorPanel2)
	return container.NewStack(bg, container.NewPadded(bar))
}

func (ui *App) buildHeader() fyne.CanvasObject {
	meta := pageMeta[ui.current]
	eyebrow := canvas.NewText(strings.ToUpper(ui.current), colorFaint)
	eyebrow.TextSize = 10
	eyebrow.FontSource = cjkFont
	ui.headerTitle = canvas.NewText(meta.title, colorText)
	ui.headerTitle.TextSize = 24
	ui.headerTitle.TextStyle = fyne.TextStyle{Bold: true}
	ui.headerTitle.FontSource = cjkFont
	ui.headerDesc = widget.NewLabel(meta.desc)
	ui.headerDesc.Wrapping = fyne.TextWrapWord
	ui.headerDesc.Importance = widget.LowImportance
	titleBox := container.NewVBox(eyebrow, ui.headerTitle, ui.headerDesc)
	ui.headerExtra = container.NewHBox()
	return container.NewBorder(nil, nil, nil, ui.headerExtra, container.NewPadded(titleBox))
}

func (ui *App) buildPage() fyne.CanvasObject {
	ui.status = ui.svc.Status()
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
	case "diagnostics":
		page = ui.pageDiagnostics()
	default:
		page = ui.pageOverview()
	}
	return container.NewPadded(page)
}

func (ui *App) showPage(name string) {
	ui.current = name
	for key, btn := range ui.navButtons {
		if key == name {
			btn.Importance = widget.HighImportance
		} else {
			btn.Importance = widget.LowImportance
		}
		btn.Refresh()
	}
	meta := pageMeta[name]
	if ui.headerTitle != nil {
		ui.headerTitle.Text = meta.title
		ui.headerTitle.Refresh()
	}
	if ui.headerDesc != nil {
		ui.headerDesc.SetText(meta.desc)
	}
	ui.scroll.Content = ui.buildPage()
	ui.scroll.Refresh()
}

func (ui *App) refresh() {
	ui.status = ui.svc.Status()
	ui.scroll.Content = ui.buildPage()
	ui.scroll.Refresh()
	if ui.headerExtra != nil {
		ui.headerExtra.Objects = nil
		ui.headerExtra.Refresh()
	}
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
	sel := widget.NewSelect(labels, func(value string) {
		for _, mode := range core.SplitModes {
			if mode.Label() == value {
				onChange(mode)
				return
			}
		}
	})
	sel.SetSelected(current.Label())
	return sel
}
