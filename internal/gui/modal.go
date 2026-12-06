package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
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
		pendingDialogs = append(pendingDialogs, func() {
			ui.showConfirmDialog(title, message, action, danger, defaultConfirm, run)
		})
		return
	}
	ui.pauseGuide()
	previous := ui.win.Canvas().Focused()
	closeWith := func(ok bool) {
		if ui.modal == nil {
			return
		}
		ui.modal = nil
		dialogWindow.Hide()
		ui.restoreFocus(previous)
		ui.resumeGuide()
		if ok && run != nil {
			run()
		}
		ui.flushPendingDialog()
	}
	cancel := newModalButton("取消", false, false, func() { closeWith(false) }, func() { closeWith(false) })
	confirm := newModalButton(action, true, danger, func() { closeWith(true) }, func() { closeWith(false) })

	msg := widget.NewLabel(message)
	msg.Wrapping = fyne.TextWrapWord
	msg.Resize(fyne.NewSize(480, 1))
	content := container.NewVBox(msg, container.NewHBox(cancel, confirm))
	d := dialog.NewCustomWithoutButtons(title, content, ui.win)
	dialogWindow = d
	d.SetOnClosed(func() {
		ui.modal = nil
		ui.restoreFocus(previous)
		ui.resumeGuide()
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
	if defaultConfirm {
		ui.win.Canvas().Focus(confirm)
	} else {
		ui.win.Canvas().Focus(cancel)
	}
}

// notice shows an informational dialog with one keyboard-complete button.
func (ui *App) notice(title, message string) {
	if ui.modal != nil {
		pendingDialogs = append(pendingDialogs, func() { ui.notice(title, message) })
		return
	}
	ui.pauseGuide()
	previous := ui.win.Canvas().Focused()
	closeWith := func() {
		if ui.modal == nil {
			return
		}
		ui.modal = nil
		dialogWindow.Hide()
		ui.restoreFocus(previous)
		ui.resumeGuide()
		ui.flushPendingDialog()
	}
	closeBtn := newModalButton("关闭", true, false, closeWith, closeWith)
	msg := widget.NewLabel(message)
	msg.Wrapping = fyne.TextWrapWord
	msg.Resize(fyne.NewSize(480, 1))
	content := container.NewVBox(msg, container.NewHBox(closeBtn))
	d := dialog.NewCustomWithoutButtons(title, content, ui.win)
	dialogWindow = d
	d.SetOnClosed(func() {
		ui.modal = nil
		ui.restoreFocus(previous)
		ui.resumeGuide()
	})
	ui.modal = &modalActions{dismiss: closeWith, confirm: closeWith, enter: closeWith}
	d.Show()
	ui.win.Canvas().Focus(closeBtn)
}

// showContent displays a scrollable, selectable report with one keyboard-
// complete close button.
func (ui *App) showContent(title string, content fyne.CanvasObject) {
	if ui.modal != nil {
		pendingDialogs = append(pendingDialogs, func() { ui.showContent(title, content) })
		return
	}
	ui.pauseGuide()
	previous := ui.win.Canvas().Focused()
	closeWith := func() {
		if ui.modal == nil {
			return
		}
		ui.modal = nil
		dialogWindow.Hide()
		ui.restoreFocus(previous)
		ui.flushPendingDialog()
	}
	closeBtn := newModalButton("关闭", true, false, closeWith, closeWith)
	body := container.NewBorder(nil, container.NewHBox(closeBtn), nil, nil, content)
	d := dialog.NewCustomWithoutButtons(title, body, ui.win)
	dialogWindow = d
	d.SetOnClosed(func() {
		ui.modal = nil
		ui.restoreFocus(previous)
		ui.resumeGuide()
	})
	ui.modal = &modalActions{dismiss: closeWith, confirm: closeWith, enter: closeWith}
	d.Show()
	ui.win.Canvas().Focus(closeBtn)
}

// dialogWindow is the currently shown custom dialog. Only the UI goroutine
// touches it.
var dialogWindow dialog.Dialog

// pendingDialogs holds dialogs that arrived while another modal was already
// open; closing a dialog opens the oldest queued one so results and errors are
// not silently lost. Only the UI goroutine touches it.
var pendingDialogs []func()

// flushPendingDialog opens the next queued dialog, if any.
func (ui *App) flushPendingDialog() {
	if ui.modal != nil || len(pendingDialogs) == 0 {
		return
	}
	next := pendingDialogs[0]
	pendingDialogs = pendingDialogs[1:]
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
