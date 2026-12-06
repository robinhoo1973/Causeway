package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func heading(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.TextStyle = fyne.TextStyle{Bold: true}
	label.SizeName = theme.SizeNameHeadingText
	return label
}

// stateHeading colors a status title by its state so that a warning is
// never shown in the success color.
func stateHeading(text string, state color.Color) *widget.Label {
	label := widget.NewLabel(text)
	label.TextStyle = fyne.TextStyle{Bold: true}
	label.SizeName = theme.SizeNameSubHeadingText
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
	label.SizeName = theme.SizeNameSubHeadingText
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
	textObj.TextSize = 12
	textObj.TextStyle = fyne.TextStyle{Bold: true}
	textBox := container.New(layout.NewCustomPaddedLayout(5, 5, 10, 10), textObj)
	return container.New(fixedHeightLayout{height: 28}, container.NewStack(rect, textBox))
}

func statusDot(color color.Color) fyne.CanvasObject {
	dot := canvas.NewCircle(color)
	return container.NewCenter(container.NewGridWrap(fyne.NewSize(8, 8), dot))
}

// fixedHeightLayout centres its child at a fixed height inside the space the
// parent allocates. HBox stretches children to the row height; this keeps
// chips and status dots from becoming tall colour blocks.
type fixedHeightLayout struct {
	height float32
}

func (l fixedHeightLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	width := float32(0)
	for _, object := range objects {
		if min := object.MinSize(); min.Width > width {
			width = min.Width
		}
	}
	return fyne.NewSize(width, l.height)
}

func (l fixedHeightLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	y := (size.Height - l.height) / 2
	for _, object := range objects {
		object.Resize(fyne.NewSize(size.Width, l.height))
		object.Move(fyne.NewPos(0, y))
	}
}

func panel(title string, content fyne.CanvasObject) fyne.CanvasObject {
	var inner fyne.CanvasObject
	if title != "" {
		inner = container.NewVBox(
			subheading(title),
			content,
		)
	} else {
		inner = content
	}
	bg := canvas.NewRectangle(colorPanel)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	bg.CornerRadius = 12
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
	type row struct {
		key, value *widget.Label
	}
	items := make([]row, 0, len(pairs)/2)
	labelWidth := float32(0)
	for i := 0; i+1 < len(pairs); i += 2 {
		key := muted(pairs[i])
		value := body(pairs[i+1])
		value.Truncation = fyne.TextTruncateEllipsis
		if width := key.MinSize().Width; width > labelWidth {
			labelWidth = width
		}
		items = append(items, row{key: key, value: value})
	}
	rows := container.NewVBox()
	for _, item := range items {
		rows.Add(container.New(kvRowLayout{labelWidth: labelWidth}, item.key, item.value))
	}
	return rows
}

// kvRowLayout keeps every key column in a group at one width so values line
// up, unlike per-row Borders whose key width depended on each label.
type kvRowLayout struct {
	labelWidth float32
}

func (l kvRowLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) != 2 {
		return fyne.NewSize(0, 0)
	}
	height := max(objects[0].MinSize().Height, objects[1].MinSize().Height)
	return fyne.NewSize(l.labelWidth+theme.Padding()+objects[1].MinSize().Width, height)
}

func (l kvRowLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) != 2 {
		return
	}
	objects[0].Resize(fyne.NewSize(l.labelWidth, size.Height))
	objects[0].Move(fyne.NewPos(0, 0))
	valueWidth := size.Width - l.labelWidth - theme.Padding()
	if valueWidth < 0 {
		valueWidth = 0
	}
	objects[1].Resize(fyne.NewSize(valueWidth, size.Height))
	objects[1].Move(fyne.NewPos(l.labelWidth+theme.Padding(), 0))
}

// tableColumn describes a weighted, optionally right-aligned data column.
type tableColumn struct {
	title  string
	weight float32
	align  fyne.TextAlign
}

func weightedTable(columns []tableColumn, rows [][]string) fyne.CanvasObject {
	if len(columns) == 0 {
		return widget.NewLabel("")
	}
	weights := make([]float32, len(columns))
	for i, column := range columns {
		weights[i] = column.weight
		if weights[i] <= 0 {
			weights[i] = 1
		}
	}
	build := func(values []string, header bool) fyne.CanvasObject {
		cells := make([]fyne.CanvasObject, len(columns))
		for i, column := range columns {
			text := ""
			if i < len(values) {
				text = values[i]
			}
			label := widget.NewLabelWithStyle(text, column.align, fyne.TextStyle{Bold: header})
			label.Truncation = fyne.TextTruncateEllipsis
			if header {
				label.Importance = widget.LowImportance
				label.SizeName = theme.SizeNameCaptionText
			}
			cells[i] = label
		}
		return container.New(columnsLayout{weights: weights}, cells...)
	}
	titles := make([]string, len(columns))
	for i, column := range columns {
		titles[i] = column.title
	}
	box := container.NewVBox(build(titles, true), widget.NewSeparator())
	for _, row := range rows {
		box.Add(build(row, false))
	}
	return box
}

type columnsLayout struct {
	weights []float32
}

func (l columnsLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	height := float32(0)
	for _, object := range objects {
		if min := object.MinSize(); min.Height > height {
			height = min.Height
		}
	}
	return fyne.NewSize(0, height)
}

func (l columnsLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	total := float32(0)
	for _, weight := range l.weights {
		total += weight
	}
	if total <= 0 {
		total = 1
	}
	x := float32(0)
	for i, object := range objects {
		weight := float32(1)
		if i < len(l.weights) {
			weight = l.weights[i]
		}
		width := size.Width * weight / total
		if i == len(objects)-1 {
			width = size.Width - x
		}
		object.Resize(fyne.NewSize(width, size.Height))
		object.Move(fyne.NewPos(x, 0))
		x += width
	}
}

// boundedWidthLayout caps a form's width while leaving it left-aligned. The
// page min width is 800; a two-column cell is about 430, so 480 only bites on
// wide windows where an 800px entry becomes hard to scan.
type boundedWidthLayout struct {
	maxWidth float32
}

func (l boundedWidthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.Size{}
	}
	min := objects[0].MinSize()
	if l.maxWidth > 0 && min.Width > l.maxWidth {
		min.Width = l.maxWidth
	}
	return min
}

func (l boundedWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	width := size.Width
	if l.maxWidth > 0 && width > l.maxWidth {
		width = l.maxWidth
	}
	objects[0].Resize(fyne.NewSize(width, objects[0].MinSize().Height))
	objects[0].Move(fyne.NewPos(0, 0))
}

func bounded(maxWidth float32, object fyne.CanvasObject) fyne.CanvasObject {
	return container.New(boundedWidthLayout{maxWidth: maxWidth}, object)
}

func field(label string, object fyne.CanvasObject) fyne.CanvasObject {
	return widget.NewForm(widget.NewFormItem(label, object))
}

func button(text string, importance widget.Importance, tapped func()) *widget.Button {
	btn := widget.NewButton(text, tapped)
	btn.Importance = importance
	return btn
}
