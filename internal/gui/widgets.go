package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func heading(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.TextStyle = fyne.TextStyle{Bold: true}
	label.Importance = widget.HighImportance
	return label
}

// stateHeading colors a status title by its state so that a warning is
// never shown in the success color.
func stateHeading(text string, state color.Color) *widget.Label {
	label := widget.NewLabel(text)
	label.TextStyle = fyne.TextStyle{Bold: true}
	switch state {
	case colorAccent:
		label.Importance = widget.SuccessImportance
	case colorAmber:
		label.Importance = widget.WarningImportance
	case colorRed:
		label.Importance = widget.DangerImportance
	}
	return label
}

func subheading(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.TextStyle = fyne.TextStyle{Bold: true}
	return label
}

func body(text string) *widget.Label {
	return widget.NewLabel(text)
}

func muted(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.Importance = widget.LowImportance
	return label
}

func wrappedMuted(text string) *widget.Label {
	label := muted(text)
	label.Wrapping = fyne.TextWrapWord
	return label
}

func wrappedBody(text string) *widget.Label {
	label := body(text)
	label.Wrapping = fyne.TextWrapWord
	return label
}

func mono(text string, size float32) *canvas.Text {
	t := canvas.NewText(text, colorText)
	t.TextSize = size
	t.FontSource = cjkFont
	return t
}

func chip(text, tone string) fyne.CanvasObject {
	fill := color.NRGBA{R: 0x14, G: 0x1d, B: 0x25, A: 0xff}
	foreground := colorMuted
	switch tone {
	case "direct", "ok":
		fill = color.NRGBA{R: 0x14, G: 0x23, B: 0x1d, A: 0xff}
		foreground = color.NRGBA{R: 0x9e, G: 0xe7, B: 0xc8, A: 0xff}
	case "proxy":
		fill = color.NRGBA{R: 0x10, G: 0x1d, B: 0x27, A: 0xff}
		foreground = color.NRGBA{R: 0xa8, G: 0xcd, B: 0xf5, A: 0xff}
	case "block", "bad":
		fill = color.NRGBA{R: 0x24, G: 0x14, B: 0x16, A: 0xff}
		foreground = color.NRGBA{R: 0xf2, G: 0xa4, B: 0xa8, A: 0xff}
	case "mixed", "warn":
		fill = color.NRGBA{R: 0x21, G: 0x1b, B: 0x12, A: 0xff}
		foreground = color.NRGBA{R: 0xe8, G: 0xc9, B: 0x8f, A: 0xff}
	}
	rect := canvas.NewRectangle(fill)
	rect.CornerRadius = 4
	textObj := canvas.NewText(text, foreground)
	textObj.TextSize = 11
	textObj.TextStyle = fyne.TextStyle{Bold: true}
	textObj.FontSource = cjkFont
	return container.NewStack(rect, container.NewPadded(textObj))
}

func statusDot(color color.Color) fyne.CanvasObject {
	dot := canvas.NewCircle(color)
	dot.Resize(fyne.NewSize(8, 8))
	return container.NewGridWrap(fyne.NewSize(12, 12), dot)
}

func panel(title string, content fyne.CanvasObject) fyne.CanvasObject {
	var inner fyne.CanvasObject
	if title != "" {
		inner = container.NewVBox(
			subheading(title),
			widget.NewSeparator(),
			content,
		)
	} else {
		inner = content
	}
	bg := canvas.NewRectangle(colorPanel)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	bg.CornerRadius = 10
	return container.NewStack(bg, container.NewPadded(inner))
}

func panelAccent(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(colorPanel)
	bg.StrokeColor = colorLine
	bg.StrokeWidth = 1
	bg.CornerRadius = 10
	return container.NewStack(bg, container.NewPadded(content))
}

func kv(pairs ...string) fyne.CanvasObject {
	rows := container.NewVBox()
	for i := 0; i+1 < len(pairs); i += 2 {
		key := muted(pairs[i])
		value := body(pairs[i+1])
		rows.Add(container.NewBorder(nil, nil, key, nil, value))
	}
	return rows
}

func dataTable(headers []string, rows [][]string) fyne.CanvasObject {
	cols := len(headers)
	if cols == 0 {
		return widget.NewLabel("")
	}
	headerCells := make([]fyne.CanvasObject, cols)
	for i, header := range headers {
		label := widget.NewLabel(header)
		label.TextStyle = fyne.TextStyle{Bold: true}
		label.Importance = widget.LowImportance
		headerCells[i] = label
	}
	box := container.NewVBox(container.NewGridWithColumns(cols, headerCells...), widget.NewSeparator())
	for _, row := range rows {
		cells := make([]fyne.CanvasObject, cols)
		for i := 0; i < cols; i++ {
			value := ""
			if i < len(row) {
				value = row[i]
			}
			cells[i] = widget.NewLabel(value)
		}
		box.Add(container.NewGridWithColumns(cols, cells...))
	}
	return box
}

func field(label string, object fyne.CanvasObject) fyne.CanvasObject {
	return widget.NewForm(widget.NewFormItem(label, object))
}

func button(text string, importance widget.Importance, tapped func()) *widget.Button {
	btn := widget.NewButton(text, tapped)
	btn.Importance = importance
	return btn
}
