package gui

import (
	"image/color"
	"os"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/platform"
)

// prepareLinuxTitlebar forces X11 when possible so the client-side titlebar
// can strip the native decorations. On native Wayland keep the native bar.
func prepareLinuxTitlebar() {
	if runtime.GOOS != "linux" || titlebarMode() == "native" {
		return
	}
	if os.Getenv("DISPLAY") == "" || !x11Available() {
		return
	}
	_ = os.Setenv("FYNE_PLATFORM", "x11")
}

func titlebarMode() string {
	if os.Getenv("CAUSEWAY_NATIVE_TITLEBAR") == "1" {
		return "native"
	}
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("CAUSEWAY_TITLEBAR")))
	if mode == "native" || mode == "custom" {
		return mode
	}
	return "auto"
}

func (ui *App) buildCustomTitlebar() fyne.CanvasObject {
	icon := logoImage(22)
	title := widget.NewLabelWithStyle("Causeway", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	left := container.NewHBox(icon, title)
	if versionText := ui.versionLabel(); versionText != "" {
		versionLabel := canvas.NewText(versionText, colorMuted)
		versionLabel.TextSize = 11
		left.Add(versionLabel)
	}

	adminLabel := "用户模式"
	if platform.IsElevated() {
		adminLabel = "管理员模式"
	}
	chips := container.NewHBox(
		chip(engineLabel(ui.status.Engine), "proxy"),
		chip(ui.status.NetworkMode.Label(), ""),
		chip(adminLabel, ""),
	)

	minBtn := newTitleControl(theme.WindowMinimizeIcon(), func() { windowMinimize() })
	ui.maxBtn = widget.NewButtonWithIcon("", theme.WindowMaximizeIcon(), ui.toggleMaximize)
	ui.maxBtn.Importance = widget.LowImportance
	maxBtn := container.NewGridWrap(fyne.NewSize(40, 40), ui.maxBtn)
	closeBtn := newTitleControl(theme.WindowCloseIcon(), ui.requestClose)
	right := container.NewHBox(chips, minBtn, maxBtn, closeBtn)

	drag := newTitleDragSurface(ui)
	content := container.NewBorder(nil, nil, left, right, drag)
	bg := canvas.NewRectangle(colorPanel2)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	inset := container.New(layout.NewCustomPaddedLayout(0, 0, 12, 0), content)
	return container.New(fixedHeightLayout{height: 40}, container.NewStack(bg, inset))
}

func (ui *App) toggleMaximize() {
	windowToggleMaximize()
	go func() {
		time.Sleep(180 * time.Millisecond)
		maximized := windowIsMaximized()
		fyne.Do(func() {
			ui.maximized = maximized
			ui.updateMaximizeIcon()
		})
	}()
}

func (ui *App) updateMaximizeIcon() {
	if ui.maxBtn == nil {
		return
	}
	icon := theme.WindowMaximizeIcon()
	if ui.maximized {
		icon = restoreIcon()
	}
	ui.maxBtn.SetIcon(icon)
}

func newTitleControl(icon fyne.Resource, tapped func()) fyne.CanvasObject {
	b := widget.NewButtonWithIcon("", icon, tapped)
	b.Importance = widget.LowImportance
	return container.NewGridWrap(fyne.NewSize(40, 40), b)
}

func (ui *App) tryCustomTitlebar() {
	if ui.titleHost == nil || ui.customTitle == nil {
		return
	}
	if titlebarMode() == "native" {
		ui.hideInAppTitlebar()
		return
	}
	nw, ok := ui.win.(driver.NativeWindow)
	if !ok {
		ui.hideInAppTitlebar()
		return
	}
	nw.RunNative(func(ctx any) {
		x11, ok := ctx.(driver.X11WindowContext)
		if !ok || x11.WindowHandle == 0 {
			fyne.Do(func() { ui.hideInAppTitlebar() })
			return
		}
		handle := x11.WindowHandle
		go func() {
			if !stripNativeTitlebar(handle) {
				fyne.Do(func() { ui.hideInAppTitlebar() })
				return
			}
			fyne.Do(func() {
				ui.titleHost.Objects = []fyne.CanvasObject{ui.customTitle}
				ui.titleHost.Refresh()
				// Replacing the titlebar changes the top Border height; the
				// parent must be asked to measure again.
				if content := ui.win.Content(); content != nil {
					content.Refresh()
					ui.win.Canvas().Refresh(content)
				}
				if ui.resizeOverlay != nil {
					ui.resizeOverlay.Show()
					ui.resizeOverlay.Refresh()
				}
				ui.maximized = windowIsMaximized()
				ui.updateMaximizeIcon()
			})
		}()
	})
}

// hideInAppTitlebar keeps the native window chrome when client-side
// decorations are not active, so Wayland/native mode never shows two title
// bars.
func (ui *App) hideInAppTitlebar() {
	if ui.titleHost != nil {
		ui.titleHost.Hide()
		ui.titleHost.Refresh()
	}
	// Hiding the root Border's top object must re-run the parent layout or the
	// reclaimed strip stays allocated until the window is resized. The custom
	// titlebar success path refreshes the content for the same reason.
	if ui.win != nil {
		if content := ui.win.Content(); content != nil {
			content.Refresh()
			ui.win.Canvas().Refresh(content)
		}
	}
}

func (ui *App) requestClose() {
	ui.hideToTray()
}

// titleDragSurface fills the non-interactive part of the custom titlebar.
type titleDragSurface struct {
	widget.BaseWidget
	ui       *App
	dragging bool
	moved    bool
}

func newTitleDragSurface(ui *App) *titleDragSurface {
	d := &titleDragSurface{ui: ui}
	d.ExtendBaseWidget(d)
	return d
}

func (d *titleDragSurface) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (d *titleDragSurface) Dragged(e *fyne.DragEvent) {
	d.moved = true
	if !d.dragging {
		d.dragging = true
		windowBeginDrag()
		time.AfterFunc(400*time.Millisecond, func() { d.dragging = false })
		return
	}
	windowFollowPointer()
}

func (d *titleDragSurface) DragEnd() {
	d.dragging = false
	time.AfterFunc(250*time.Millisecond, func() { d.moved = false })
}

func (d *titleDragSurface) DoubleTapped(*fyne.PointEvent) {
	if d.ui != nil && !d.moved {
		d.ui.toggleMaximize()
	}
}

// resizeSurface restores a resize affordance after server decorations are
// removed. It is harmless on native windows because the X11 handle is unset.
type resizeSurface struct {
	widget.BaseWidget
	ui       *App
	dir      int
	dragging bool
}

func newResizeSurface(u *App, dir int) *resizeSurface {
	r := &resizeSurface{ui: u, dir: dir}
	r.ExtendBaseWidget(r)
	return r
}

func (r *resizeSurface) Dragged(e *fyne.DragEvent) {
	if !r.dragging {
		r.dragging = true
		time.AfterFunc(400*time.Millisecond, func() { r.dragging = false })
		return
	}
	windowResizeBy(r.dir, int(e.Dragged.DX), int(e.Dragged.DY))
}

func (r *resizeSurface) DragEnd() { r.dragging = false }

func restoreIcon() fyne.Resource {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><path fill="none" stroke="#e9eef5" stroke-width="1.2" d="M5 3h7v7H5zM3 6h2v6h6v2H3z"/></svg>`
	return fyne.NewStaticResource("windowRestore", []byte(svg))
}

// newResizeOverlay adds invisible 6px edge/corner grips after the native
// decorations are removed. The center is empty, so normal clicks fall through.
func newResizeOverlay(u *App) *fyne.Container {
	surfaces := make([]fyne.CanvasObject, 8)
	for i := range surfaces {
		surfaces[i] = newResizeSurface(u, i)
	}
	return container.New(&resizeOverlayLayout{}, surfaces...)
}

type resizeOverlayLayout struct{}

func (l *resizeOverlayLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(1, 1)
}

func (l *resizeOverlayLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	const (
		edge   = 8
		corner = 16
	)
	if len(objects) != 8 || size.Width <= corner*2 || size.Height <= corner*2 {
		for _, o := range objects {
			o.Hide()
		}
		return
	}
	w, h := size.Width, size.Height
	positions := []fyne.Position{
		fyne.NewPos(0, 0),
		fyne.NewPos(corner, 0),
		fyne.NewPos(w-corner, 0),
		fyne.NewPos(w-edge, corner),
		fyne.NewPos(w-corner, h-corner),
		fyne.NewPos(corner, h-edge),
		fyne.NewPos(0, h-corner),
		fyne.NewPos(0, corner),
	}
	sizes := []fyne.Size{
		fyne.NewSize(corner, corner),
		fyne.NewSize(w-2*corner, edge),
		fyne.NewSize(corner, corner),
		fyne.NewSize(edge, h-2*corner),
		fyne.NewSize(corner, corner),
		fyne.NewSize(w-2*corner, edge),
		fyne.NewSize(corner, corner),
		fyne.NewSize(edge, h-2*corner),
	}
	for i, o := range objects {
		o.Show()
		o.Move(positions[i])
		o.Resize(sizes[i])
		o.Refresh()
	}
}

func (r *resizeSurface) CreateRenderer() fyne.WidgetRenderer {
	rect := canvas.NewRectangle(color.Transparent)
	rect.SetMinSize(fyne.NewSize(24, 24))
	if r.dir == 4 && r.ui != nil {
		glyph := canvas.NewText("◢", theme.Color(theme.ColorNameDisabled))
		glyph.TextSize = 12
		glyph.Alignment = fyne.TextAlignCenter
		return widget.NewSimpleRenderer(container.NewStack(rect, container.NewCenter(glyph)))
	}
	return widget.NewSimpleRenderer(rect)
}

func (r *resizeSurface) Cursor() desktop.Cursor {
	switch r.dir {
	case 0, 4:
		return desktop.NWSEResizeCursor
	case 1, 5:
		return desktop.VResizeCursor
	case 2, 6:
		return desktop.NESWResizeCursor
	default:
		return desktop.HResizeCursor
	}
}
