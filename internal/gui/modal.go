package gui

import (
	"image/color"
	"strings"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	dialogWidth       = 520
	dialogBodyMax     = 340
	dialogMinWidth    = 420
	dialogMinHeight   = 140
	dialogBodyPadding = 24
)

// modalActions lets the window-level key handler dismiss or confirm a custom
// dialog even when the dialog itself has no focused button yet.
type modalActions struct {
	dismiss func()
	confirm func()
	// enter is the action the window-level Enter key runs. Confirm prompts
	// with a safe default keep dismiss so a lost focus cannot trigger the
	// destructive action.
	enter func()
}

// modalButton is a focusable dialog button. Fyne's stock button only reacts
// to Space, and the stock dialog has no Escape/Enter handling, so a focused
// modal button handles Enter, Space and Escape itself.
type modalButton struct {
	widget.BaseWidget
	text     string
	primary  bool
	danger   bool
	focused  bool
	hovered  bool
	onTap    func()
	onCancel func()
}

func newModalButton(text string, primary, danger bool, onTap, onCancel func()) *modalButton {
	button := &modalButton{text: text, primary: primary, danger: danger, onTap: onTap, onCancel: onCancel}
	button.ExtendBaseWidget(button)
	return button
}

func (b *modalButton) MinSize() fyne.Size {
	width := fyne.MeasureText(b.text, 14, fyne.TextStyle{}).Width + 36
	return fyne.NewSize(width, 36)
}

func (b *modalButton) Tapped(*fyne.PointEvent) {
	if b.onTap != nil {
		b.onTap()
	}
}

func (b *modalButton) FocusGained()   { b.focused = true; b.Refresh() }
func (b *modalButton) FocusLost()     { b.focused = false; b.Refresh() }
func (b *modalButton) TypedRune(rune) {}
func (b *modalButton) TypedKey(event *fyne.KeyEvent) {
	switch event.Name {
	case fyne.KeyReturn, fyne.KeyEnter, fyne.KeySpace:
		if b.onTap != nil {
			b.onTap()
		}
	case fyne.KeyEscape:
		if b.onCancel != nil {
			b.onCancel()
		}
	}
}

func (b *modalButton) AccessibilityLabel() string             { return b.text }
func (b *modalButton) AccessibilityRole() fyne.AccessibleRole { return fyne.AccessibleRoleButton }

func (b *modalButton) MouseIn(*desktop.MouseEvent)    { b.hovered = true; b.Refresh() }
func (b *modalButton) MouseMoved(*desktop.MouseEvent) {}
func (b *modalButton) MouseOut()                      { b.hovered = false; b.Refresh() }

func (b *modalButton) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (b *modalButton) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(colorPanel2)
	bg.CornerRadius = 8
	focus := canvas.NewRectangle(color.Transparent)
	focus.StrokeColor = colorBlue
	focus.StrokeWidth = 2
	focus.CornerRadius = 8
	focus.Hide()
	label := canvas.NewText(b.text, colorText)
	label.TextSize = 14
	renderer := &modalButtonRenderer{button: b, bg: bg, focus: focus, label: label}
	renderer.Refresh()
	return renderer
}

type modalButtonRenderer struct {
	button *modalButton
	bg     *canvas.Rectangle
	focus  *canvas.Rectangle
	label  *canvas.Text
}

func (r *modalButtonRenderer) Layout(size fyne.Size) {
	r.bg.Move(fyne.NewPos(0, 0))
	r.bg.Resize(size)
	r.focus.Move(fyne.NewPos(0, 0))
	r.focus.Resize(size)
	r.label.Move(fyne.NewPos(0, 0))
	r.label.Resize(size)
	r.label.Alignment = fyne.TextAlignCenter
}

func (r *modalButtonRenderer) MinSize() fyne.Size { return r.button.MinSize() }

func (r *modalButtonRenderer) Refresh() {
	if r.button.focused {
		r.focus.Show()
	} else {
		r.focus.Hide()
	}
	switch {
	case r.button.danger:
		r.bg.FillColor = colorRed
		r.label.Color = colorBackground
	case r.button.primary:
		r.bg.FillColor = colorAccent
		r.label.Color = colorBackground
	case r.button.hovered:
		r.bg.FillColor = colorPanel2
		r.label.Color = colorText
	default:
		r.bg.FillColor = colorPanel2
		r.label.Color = colorText
	}
	r.bg.Refresh()
	r.focus.Refresh()
	r.label.Refresh()
}

func (r *modalButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.focus, r.label}
}

func (r *modalButtonRenderer) Destroy() {}

// confirm keeps the old call shape but uses the keyboard-complete modal.
func (ui *App) confirm(title, message, action string, run func()) {
	ui.showConfirmDialog(title, message, action, true, true, run)
}

// confirmSafe focuses "取消" by default; used for discard/exit prompts.
func (ui *App) confirmSafe(title, message, action string, run func()) {
	ui.showConfirmDialog(title, message, action, false, false, run)
}

// confirmNormal uses the primary accent for non-destructive confirmations.
func (ui *App) confirmNormal(title, message, action string, run func()) {
	ui.showConfirmDialog(title, message, action, false, true, run)
}

func (ui *App) showConfirmDialog(title, message, action string, danger, defaultConfirm bool, run func()) {
	if ui.modal != nil {
		ui.pendingDialogs = append(ui.pendingDialogs, func() {
			ui.showConfirmDialog(title, message, action, danger, defaultConfirm, run)
		})
		return
	}
	ui.pauseGuide()
	previous := ui.win.Canvas().Focused()
	closing := false
	var removeKeys func()
	closeWith := func(ok bool) {
		if ui.modal == nil {
			return
		}
		ui.modal = nil
		removeKeys()
		closing = true
		ui.dialogWindow.Hide()
		closing = false
		if ok && run != nil {
			run()
		}
		if ui.modal == nil {
			ui.restoreFocus(previous)
			ui.resumeGuide()
			ui.flushPendingDialog()
		}
	}
	cancel := newModalButton("取消", false, false, func() { closeWith(false) }, func() { closeWith(false) })
	confirm := newModalButton(action, true, danger, func() { closeWith(true) }, func() { closeWith(false) })

	content := container.NewVBox(dialogMessage(message), container.NewHBox(cancel, confirm))
	d := dialog.NewCustomWithoutButtons(title, content, ui.win)
	ui.dialogWindow = d
	removeKeys = ui.bindDialogKeys(func() { closeWith(false) }, func() {
		if defaultConfirm {
			closeWith(true)
		} else {
			closeWith(false)
		}
	})
	d.SetOnClosed(func() {
		if closing {
			return
		}
		ui.modal = nil
		removeKeys()
		ui.restoreFocus(previous)
		ui.resumeGuide()
		ui.flushPendingDialog()
	})
	ui.modal = &modalActions{
		dismiss: func() { closeWith(false) },
		confirm: func() { closeWith(true) },
		enter: func() {
			if defaultConfirm {
				closeWith(true)
			} else {
				closeWith(false)
			}
		},
	}
	d.Show()
	ui.fitDialog(d, content)
	if defaultConfirm {
		ui.win.Canvas().Focus(confirm)
	} else {
		ui.win.Canvas().Focus(cancel)
	}
}

// notice shows an informational dialog with one keyboard-complete button.
func (ui *App) notice(title, message string) {
	if ui.modal != nil {
		ui.pendingDialogs = append(ui.pendingDialogs, func() { ui.notice(title, message) })
		return
	}
	ui.pauseGuide()
	previous := ui.win.Canvas().Focused()
	closing := false
	var removeKeys func()
	closeWith := func() {
		if ui.modal == nil {
			return
		}
		ui.modal = nil
		removeKeys()
		closing = true
		ui.dialogWindow.Hide()
		closing = false
		ui.restoreFocus(previous)
		ui.resumeGuide()
		ui.flushPendingDialog()
	}
	closeBtn := newModalButton("关闭", true, false, closeWith, closeWith)
	content := container.NewVBox(dialogMessage(message), container.NewHBox(closeBtn))
	d := dialog.NewCustomWithoutButtons(title, content, ui.win)
	ui.dialogWindow = d
	removeKeys = ui.bindDialogKeys(closeWith, closeWith)
	d.SetOnClosed(func() {
		if closing {
			return
		}
		ui.modal = nil
		removeKeys()
		ui.restoreFocus(previous)
		ui.resumeGuide()
		ui.flushPendingDialog()
	})
	ui.modal = &modalActions{dismiss: closeWith, confirm: closeWith, enter: closeWith}
	d.Show()
	ui.fitDialog(d, content)
	ui.win.Canvas().Focus(closeBtn)
}

// showContent displays a scrollable, selectable report with one keyboard-
// complete close button.
func (ui *App) showContent(title string, content fyne.CanvasObject) {
	if ui.modal != nil {
		ui.pendingDialogs = append(ui.pendingDialogs, func() { ui.showContent(title, content) })
		return
	}
	ui.pauseGuide()
	previous := ui.win.Canvas().Focused()
	closing := false
	var removeKeys func()
	closeWith := func() {
		if ui.modal == nil {
			return
		}
		ui.modal = nil
		removeKeys()
		closing = true
		ui.dialogWindow.Hide()
		closing = false
		ui.restoreFocus(previous)
		ui.resumeGuide()
		ui.flushPendingDialog()
	}
	closeBtn := newModalButton("关闭", true, false, closeWith, closeWith)
	body := container.NewBorder(nil, container.NewHBox(closeBtn), nil, nil, content)
	d := dialog.NewCustomWithoutButtons(title, body, ui.win)
	ui.dialogWindow = d
	removeKeys = ui.bindDialogKeys(closeWith, closeWith)
	d.SetOnClosed(func() {
		if closing {
			return
		}
		ui.modal = nil
		removeKeys()
		ui.restoreFocus(previous)
		ui.resumeGuide()
		ui.flushPendingDialog()
	})
	ui.modal = &modalActions{dismiss: closeWith, confirm: closeWith, enter: closeWith}
	d.Show()
	ui.fitDialog(d, body)
	ui.win.Canvas().Focus(closeBtn)
}

type dialogKeyShortcut struct{ name string }

func (s dialogKeyShortcut) ShortcutName() string { return s.name }

// bindDialogKeys registers Escape/Enter as canvas shortcuts, so they still
// work after clicking a selectable report (whose TypedKey would otherwise eat
// them). The returned func removes both shortcuts.
func (ui *App) bindDialogKeys(dismiss, enter func()) func() {
	canvas := ui.win.Canvas()
	escape := dialogKeyShortcut{name: "causeway.dialog.escape"}
	ret := dialogKeyShortcut{name: "causeway.dialog.enter"}
	canvas.AddShortcut(escape, func(fyne.Shortcut) { dismiss() })
	canvas.AddShortcut(ret, func(fyne.Shortcut) { enter() })
	return func() {
		canvas.RemoveShortcut(escape)
		canvas.RemoveShortcut(ret)
	}
}

// dialogMessage pre-wraps text so Fyne does not size a dialog from the
// unwrapped single-line minimum, and caps the body height with a scroll.
func dialogMessage(message string) fyne.CanvasObject {
	label := widget.NewLabel(wrapDialogText(message, dialogWidth-dialogBodyPadding*2))
	scroll := container.NewVScroll(label)
	height := label.MinSize().Height
	if height > dialogBodyMax {
		height = dialogBodyMax
	}
	if height < 28 {
		height = 28
	}
	scroll.SetMinSize(fyne.NewSize(dialogWidth-dialogBodyPadding*2, height))
	return scroll
}

// wrapDialogText breaks at spaces when possible and at rune boundaries for
// CJK text, measuring with the current theme font.
func wrapDialogText(text string, maxWidth float32) string {
	textSize := fyne.CurrentApp().Settings().Theme().Size(theme.SizeNameText)
	measure := func(value []rune) float32 {
		return fyne.MeasureText(string(value), textSize, fyne.TextStyle{}).Width
	}
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		var line []rune
		for _, r := range paragraph {
			if len(line) == 0 || measure(append(line, r)) <= maxWidth {
				line = append(line, r)
				continue
			}
			lastSpace := -1
			for i := len(line) - 1; i >= 0; i-- {
				if unicode.IsSpace(line[i]) {
					lastSpace = i
					break
				}
			}
			if lastSpace >= 0 {
				lines = append(lines, string(line[:lastSpace]))
				line = append([]rune(nil), line[lastSpace+1:]...)
				if measure(append(line, r)) > maxWidth && len(line) > 0 {
					lines = append(lines, string(line))
					line = []rune{r}
				} else {
					line = append(line, r)
				}
				continue
			}
			lines = append(lines, string(line))
			line = []rune{r}
		}
		lines = append(lines, string(line))
	}
	return strings.Join(lines, "\n")
}

// fitDialog sizes a custom dialog to its content, clamped to the window so a
// long warning cannot push its buttons below the screen.
func (ui *App) fitDialog(d dialog.Dialog, content fyne.CanvasObject) {
	canvasSize := ui.win.Canvas().Size()
	width := max(content.MinSize().Width+dialogBodyPadding, float32(dialogMinWidth))
	height := max(content.MinSize().Height+dialogBodyPadding, float32(dialogMinHeight))
	if canvasSize.Width > 0 {
		width = min(width, canvasSize.Width-dialogBodyPadding)
	}
	if canvasSize.Height > 0 {
		height = min(height, canvasSize.Height-dialogBodyPadding*2)
	}
	width = max(width, 200)
	height = max(height, 80)
	d.Resize(fyne.NewSize(width, height))
}

// flushPendingDialog opens the next queued dialog, if any.
func (ui *App) flushPendingDialog() {
	if ui.modal != nil || len(ui.pendingDialogs) == 0 {
		return
	}
	next := ui.pendingDialogs[0]
	ui.pendingDialogs = ui.pendingDialogs[1:]
	next()
}

// restoreFocus gives focus back to the widget that had it before the dialog
// opened. A status refresh can rebuild the page while the dialog is open; the
// captured widget is then detached, and focusing it would log an error and
// leave keystrokes aimed at the invisible widget, so clear the focus instead.
func (ui *App) restoreFocus(previous fyne.Focusable) {
	if previous == nil {
		return
	}
	if object, ok := previous.(fyne.CanvasObject); ok {
		if _, found := ui.objectPosition(object); !found {
			ui.win.Canvas().Unfocus()
			return
		}
	}
	ui.win.Canvas().Focus(previous)
}
