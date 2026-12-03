package gui

import (
	_ "embed"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
)

//go:embed assets/causeway.png
var causewayIconPNG []byte

var causewayIcon = fyne.NewStaticResource("causeway.png", causewayIconPNG)

func logoImage(size float32) fyne.CanvasObject {
	image := canvas.NewImageFromResource(causewayIcon)
	image.FillMode = canvas.ImageFillContain
	return container.NewGridWrap(fyne.NewSize(size, size), image)
}
