package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// tabView replaces container.AppTabs because Fyne 2.8's tab buttons are not
// focusable. Each chip is a focusable widget that supports Enter/Space and
// Left/Right, while keeping the AppTabs-like Items API used by the pages.
type tabView struct {
	widget.BaseWidget
	ui        *App
	key       string
	Items     []*container.TabItem
	selected  int
	bar       *fyne.Container
	stack     *fyne.Container
	separator *widget.Separator
	chips     []*tabChip
}

func (ui *App) tabs(key string, items ...*container.TabItem) *tabView {
	view := &tabView{ui: ui, key: key, Items: items}
	view.ExtendBaseWidget(view)
	view.bar = container.NewHBox()
	view.stack = container.NewStack()
	view.separator = widget.NewSeparator()
	view.selected = ui.tabIndex[key]
	if view.selected < 0 || view.selected >= len(items) {
		view.selected = 0
	}
	for index, item := range items {
		index := index
		chip := newTabChip(item.Text, func() { view.Select(index) })
		chip.onPrev = func() { view.SelectAndFocus((view.selected - 1 + len(items)) % len(items)) }
		chip.onNext = func() { view.SelectAndFocus((view.selected + 1) % len(items)) }
		chip.selected = index == view.selected
		view.chips = append(view.chips, chip)
		view.bar.Add(chip)
	}
	view.syncContent()
	return view
}

func (v *tabView) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewVBox(
		v.bar,
		v.separator,
		v.stack,
	))
}

func (v *tabView) Select(index int) {
	if index < 0 || index >= len(v.Items) {
		return
	}
	v.selected = index
	v.ui.tabIndex[v.key] = index
	for i, chip := range v.chips {
		chip.SetSelected(i == index)
	}
	v.syncContent()
	v.bar.Refresh()
}

// SetContent replaces one tab body, used when the flow tab follows a mode.
func (v *tabView) SetContent(index int, content fyne.CanvasObject) {
	if index < 0 || index >= len(v.Items) || content == nil {
		return
	}
	v.Items[index].Content = content
	v.syncContent()
	v.Refresh()
	if v.ui != nil {
		v.ui.remeasurePage()
	}
}

// MinSize accounts for every tab body, not just the selected one: hidden
// Stack children are skipped by Fyne, so a taller tab would otherwise be laid
// out at the initial tab's height and clipped when selected.
func (v *tabView) MinSize() fyne.Size {
	v.ExtendBaseWidget(v)
	if v.bar == nil || v.separator == nil {
		return fyne.Size{}
	}
	bar := v.bar.MinSize()
	size := fyne.NewSize(bar.Width, bar.Height+v.separator.MinSize().Height)
	for _, item := range v.Items {
		if item == nil || item.Content == nil {
			continue
		}
		min := item.Content.MinSize()
		size.Width = max(size.Width, min.Width)
		size.Height = max(size.Height, bar.Height+v.separator.MinSize().Height+min.Height)
	}
	return size
}

func (v *tabView) syncContent() {
	objects := make([]fyne.CanvasObject, len(v.Items))
	for i, item := range v.Items {
		if i == v.selected {
			item.Content.Show()
		} else {
			item.Content.Hide()
		}
		objects[i] = item.Content
	}
	v.stack.Objects = objects
	v.stack.Refresh()
}

func (v *tabView) SelectAndFocus(index int) {
	v.Select(index)
	if index < 0 || index >= len(v.chips) {
		return
	}
	if canvas := fyne.CurrentApp().Driver().CanvasForObject(v.chips[index]); canvas != nil {
		canvas.Focus(v.chips[index])
	}
}

type tabChip struct {
	widget.BaseWidget
	text     string
	selected bool
	focused  bool
	hovered  bool
	onTap    func()
	onPrev   func()
	onNext   func()
}

func newTabChip(text string, onTap func()) *tabChip {
	chip := &tabChip{text: text, onTap: onTap}
	chip.ExtendBaseWidget(chip)
	return chip
}

func (c *tabChip) SetSelected(selected bool) {
	if c.selected == selected {
		return
	}
	c.selected = selected
	c.Refresh()
}

func (c *tabChip) MinSize() fyne.Size {
	width := fyne.MeasureText(c.text, 14, fyne.TextStyle{}).Width + 28
	return fyne.NewSize(width, 40)
}

func (c *tabChip) Tapped(*fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap()
	}
}

func (c *tabChip) FocusGained()   { c.focused = true; c.Refresh() }
func (c *tabChip) FocusLost()     { c.focused = false; c.Refresh() }
func (c *tabChip) TypedRune(rune) {}
func (c *tabChip) TypedKey(event *fyne.KeyEvent) {
	switch event.Name {
	case fyne.KeyReturn, fyne.KeyEnter, fyne.KeySpace:
		if c.onTap != nil {
			c.onTap()
		}
	case fyne.KeyLeft:
		if c.onPrev != nil {
			c.onPrev()
		}
	case fyne.KeyRight:
		if c.onNext != nil {
			c.onNext()
		}
	}
}

func (c *tabChip) AccessibilityLabel() string             { return c.text }
func (c *tabChip) AccessibilityRole() fyne.AccessibleRole { return fyne.AccessibleRoleButton }

func (c *tabChip) MouseIn(*desktop.MouseEvent)    { c.hovered = true; c.Refresh() }
func (c *tabChip) MouseMoved(*desktop.MouseEvent) {}
func (c *tabChip) MouseOut()                      { c.hovered = false; c.Refresh() }

func (c *tabChip) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (c *tabChip) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 8
	focus := canvas.NewRectangle(color.Transparent)
	focus.StrokeColor = colorBlue
	focus.StrokeWidth = 2
	focus.CornerRadius = 8
	focus.Hide()
	label := canvas.NewText(c.text, colorMuted)
	label.TextSize = 14
	renderer := &tabChipRenderer{chip: c, bg: bg, focus: focus, label: label}
	renderer.Refresh()
	return renderer
}

type tabChipRenderer struct {
	chip  *tabChip
	bg    *canvas.Rectangle
	focus *canvas.Rectangle
	label *canvas.Text
}

func (r *tabChipRenderer) Layout(size fyne.Size) {
	inset := float32(4)
	r.bg.Move(fyne.NewPos(inset, 4))
	r.bg.Resize(fyne.NewSize(size.Width-2*inset, size.Height-8))
	r.focus.Move(fyne.NewPos(inset, 4))
	r.focus.Resize(fyne.NewSize(size.Width-2*inset, size.Height-8))
	r.label.Move(fyne.NewPos(0, 0))
	r.label.Resize(fyne.NewSize(size.Width, size.Height))
	r.label.Alignment = fyne.TextAlignCenter
}

func (r *tabChipRenderer) MinSize() fyne.Size { return r.chip.MinSize() }

func (r *tabChipRenderer) Refresh() {
	if r.chip.focused {
		r.focus.Show()
	} else {
		r.focus.Hide()
	}
	switch {
	case r.chip.selected:
		r.bg.FillColor = colorAccentDim
		r.label.Color = colorAccent
	case r.chip.hovered:
		r.bg.FillColor = colorPanel2
		r.label.Color = colorText
	default:
		r.bg.FillColor = color.Transparent
		r.label.Color = colorMuted
	}
	r.bg.Refresh()
	r.focus.Refresh()
	r.label.Refresh()
}

func (r *tabChipRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.focus, r.label}
}

func (r *tabChipRenderer) Destroy() {}
