package gui

import (
	_ "embed"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

//go:embed assets/DroidSansFallbackFull.ttf
var cjkFontData []byte

//go:embed assets/CausewaySansSC-Bold.otf
var cjkBoldFontData []byte

var (
	cjkFont     = fyne.NewStaticResource("DroidSansFallbackFull.ttf", cjkFontData)
	cjkBoldFont = fyne.NewStaticResource("CausewaySansSC-Bold.otf", cjkBoldFontData)
)

var (
	colorBackground = color.NRGBA{R: 0x0b, G: 0x0e, B: 0x12, A: 0xff}
	colorPanel      = color.NRGBA{R: 0x14, G: 0x1a, B: 0x22, A: 0xff}
	colorPanel2     = color.NRGBA{R: 0x18, G: 0x1f, B: 0x28, A: 0xff}
	colorLine       = color.NRGBA{R: 0x27, G: 0x32, B: 0x3e, A: 0xff}
	colorLineSoft   = color.NRGBA{R: 0x1d, G: 0x27, B: 0x31, A: 0xff}
	colorText       = color.NRGBA{R: 0xe9, G: 0xee, B: 0xf5, A: 0xff}
	colorMuted      = color.NRGBA{R: 0x8f, G: 0x9c, B: 0xaa, A: 0xff}
	// colorFaint renders low-importance labels and placeholders; #7d8a98 keeps
	// them at >= 4.5:1 (WCAG AA) on the panel and status bar backgrounds.
	colorFaint     = color.NRGBA{R: 0x7d, G: 0x8a, B: 0x98, A: 0xff}
	colorAccent    = color.NRGBA{R: 0x58, G: 0xd3, B: 0xa5, A: 0xff}
	colorAccentDim = color.NRGBA{R: 0x1b, G: 0x2b, B: 0x25, A: 0xff}
	colorBlue      = color.NRGBA{R: 0x6c, G: 0xb6, B: 0xff, A: 0xff}
	colorAmber     = color.NRGBA{R: 0xe8, G: 0xb4, B: 0x5a, A: 0xff}
	colorRed       = color.NRGBA{R: 0xf0, G: 0x71, B: 0x78, A: 0xff}
)

type causewayTheme struct{}

func (causewayTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return colorBackground
	case theme.ColorNameForeground:
		return colorText
	case theme.ColorNamePrimary:
		return colorAccent
	case theme.ColorNameHyperlink:
		return colorBlue
	case theme.ColorNameFocus:
		// A translucent overlay: Fyne blends this over the button background.
		// Blue stays visible on the green primary and red danger fills, where
		// the old accent-tinted focus colour disappeared.
		return color.NRGBA{R: 0x6c, G: 0xb6, B: 0xff, A: 0x80}
	case theme.ColorNameSelection:
		return color.NRGBA{R: 0x58, G: 0xd3, B: 0xa5, A: 0x66}
	case theme.ColorNameButton:
		return colorPanel2
	case theme.ColorNameDisabledButton:
		return colorLineSoft
	case theme.ColorNameDisabled:
		return colorFaint
	case theme.ColorNameHover:
		// Translucent white keeps white-on-panel and dark-on-primary button
		// labels readable while still giving a visible hover response.
		return color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1f}
	case theme.ColorNamePressed:
		return color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}
	case theme.ColorNameInputBackground:
		return color.NRGBA{R: 0x0e, G: 0x14, B: 0x1a, A: 0xff}
	case theme.ColorNameInputBorder:
		// 3.2:1 against the panel and 3.4:1 against the input fill.
		return color.NRGBA{R: 0x5a, G: 0x6b, B: 0x7d, A: 0xff}
	case theme.ColorNamePlaceHolder:
		return colorFaint
	case theme.ColorNameHeaderBackground:
		return colorPanel2
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return colorPanel
	case theme.ColorNameSeparator:
		return colorLineSoft
	case theme.ColorNameShadow:
		return color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x99}
	case theme.ColorNameError:
		return colorRed
	case theme.ColorNameSuccess:
		return colorAccent
	case theme.ColorNameWarning:
		return colorAmber
	case theme.ColorNameScrollBar:
		return color.NRGBA{R: 0x5a, G: 0x6b, B: 0x7d, A: 0xff}
	case theme.ColorNameScrollBarBackground:
		return colorBackground
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnError,
		theme.ColorNameForegroundOnSuccess, theme.ColorNameForegroundOnWarning:
		return colorBackground
	case theme.ColorNameInnerWindowBorder, theme.ColorNameInnerWindowBorderInactive:
		return colorLine
	default:
		return theme.DefaultTheme().Color(name, theme.VariantDark)
	}
}

func (causewayTheme) Font(style fyne.TextStyle) fyne.Resource {
	if style.Monospace {
		return theme.DefaultTheme().Font(style)
	}
	if style.Bold {
		return cjkBoldFont
	}
	return cjkFont
}

func (causewayTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return theme.DefaultTheme().Icon(name)
}

func (causewayTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 8
	case theme.SizeNameInnerPadding:
		return 8
	case theme.SizeNameText:
		return 14
	case theme.SizeNameHeadingText:
		return 22
	case theme.SizeNameSubHeadingText:
		return 16
	case theme.SizeNameCaptionText:
		return 12
	case theme.SizeNameLineSpacing:
		return 6
	case theme.SizeNameInputBorder:
		return 1
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameButtonRadius:
		return 8
	case theme.SizeNameCardRadius:
		return 12
	case theme.SizeNameScrollBar:
		return 10
	case theme.SizeNameScrollBarSmall:
		return 6
	case theme.SizeNameSeparatorThickness:
		return 1
	case theme.SizeNameInlineIcon:
		return 16
	default:
		return theme.DefaultTheme().Size(name)
	}
}
