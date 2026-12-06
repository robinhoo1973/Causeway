package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// navItem is a left-aligned sidebar entry with a fixed icon column. Fyne's
// stock ButtonWithIcon centers its content, which leaves every label at a
// different x position; this widget keeps icon and text on one grid.
type navItem struct {
	widget.BaseWidget
	label    string
	icon     fyne.Resource
	selected bool
	hovered  bool
	focused  bool
	onTap    func()
}

func newNavItem(label string, icon fyne.Resource, onTap func()) *navItem {
	item := &navItem{label: label, icon: icon, onTap: onTap}
	item.ExtendBaseWidget(item)
	return item
}

func (n *navItem) SetSelected(selected bool) {
	if n.selected == selected {
		return
	}
	n.selected = selected
	n.Refresh()
}

func (n *navItem) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 8
	accent := canvas.NewRectangle(color.Transparent)
	focus := canvas.NewRectangle(color.Transparent)
	focus.StrokeColor = colorBlue
	focus.StrokeWidth = 2
	focus.CornerRadius = 8
	focus.Hide()
	icon := widget.NewIcon(n.icon)
	label := canvas.NewText(n.label, colorText)
	label.TextSize = 14
	r := &navItemRenderer{item: n, bg: bg, accent: accent, focus: focus, icon: icon, label: label}
	r.Refresh()
	return r
}

func (n *navItem) MinSize() fyne.Size {
	return fyne.NewSize(236, 44)
}

func (n *navItem) Tapped(*fyne.PointEvent) {
	if n.onTap != nil {
		n.onTap()
	}
}

func (n *navItem) FocusGained()   { n.focused = true; n.Refresh() }
func (n *navItem) FocusLost()     { n.focused = false; n.Refresh() }
func (n *navItem) TypedRune(rune) {}
func (n *navItem) TypedKey(event *fyne.KeyEvent) {
	switch event.Name {
	case fyne.KeyReturn, fyne.KeyEnter, fyne.KeySpace:
		n.Tapped(nil)
	}
}

func (n *navItem) AccessibilityLabel() string             { return n.label }
func (n *navItem) AccessibilityRole() fyne.AccessibleRole { return fyne.AccessibleRoleButton }

func (n *navItem) MouseIn(*desktop.MouseEvent)    { n.hovered = true; n.Refresh() }
func (n *navItem) MouseMoved(*desktop.MouseEvent) {}
func (n *navItem) MouseOut()                      { n.hovered = false; n.Refresh() }

func (n *navItem) Cursor() desktop.Cursor { return desktop.PointerCursor }

type navItemRenderer struct {
	item   *navItem
	bg     *canvas.Rectangle
	accent *canvas.Rectangle
	focus  *canvas.Rectangle
	icon   *widget.Icon
	label  *canvas.Text
}

func (r *navItemRenderer) Layout(size fyne.Size) {
	const (
		inset  = 8
		iconX  = 18
		iconSz = 22
		gap    = 12
	)
	r.bg.Move(fyne.NewPos(inset, 2))
	r.bg.Resize(fyne.NewSize(size.Width-2*inset, size.Height-4))
	r.focus.Move(fyne.NewPos(inset, 2))
	r.focus.Resize(fyne.NewSize(size.Width-2*inset, size.Height-4))

	if r.item.selected {
		r.accent.Show()
		r.accent.Move(fyne.NewPos(inset+1, 12))
		r.accent.Resize(fyne.NewSize(3, size.Height-24))
	} else {
		r.accent.Hide()
	}

	r.icon.Move(fyne.NewPos(iconX, (size.Height-iconSz)/2))
	r.icon.Resize(fyne.NewSize(iconSz, iconSz))
	// Give the text the full row height; the painter centres it vertically,
	// so it keeps working when the theme font size changes.
	r.label.Move(fyne.NewPos(iconX+iconSz+gap, 0))
	r.label.Resize(fyne.NewSize(size.Width-(iconX+iconSz+gap)-12, size.Height))
}

func (r *navItemRenderer) MinSize() fyne.Size { return r.item.MinSize() }

func (r *navItemRenderer) Refresh() {
	if r.item.focused {
		r.focus.Show()
	} else {
		r.focus.Hide()
	}
	if r.item.selected {
		r.bg.FillColor = colorAccentDim
		r.accent.FillColor = colorAccent
		r.label.Color = colorAccent
		r.icon.SetResource(theme.NewPrimaryThemedResource(r.item.icon))
	} else {
		r.label.Color = colorText
		r.icon.SetResource(r.item.icon)
		if r.item.hovered {
			r.bg.FillColor = colorPanel2
		} else {
			r.bg.FillColor = color.Transparent
		}
	}
	r.bg.Refresh()
	r.accent.Refresh()
	r.focus.Refresh()
	r.label.Refresh()
	r.icon.Refresh()
}

func (r *navItemRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.accent, r.focus, r.icon, r.label}
}

func (r *navItemRenderer) Destroy() {}

func hSpace(width float32) fyne.CanvasObject {
	rect := canvas.NewRectangle(color.Transparent)
	rect.SetMinSize(fyne.NewSize(width, 1))
	return rect
}

func vSpace(height float32) fyne.CanvasObject {
	rect := canvas.NewRectangle(color.Transparent)
	rect.SetMinSize(fyne.NewSize(1, height))
	return rect
}
