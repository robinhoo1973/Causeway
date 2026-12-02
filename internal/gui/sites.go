package gui

import (
	"embed"
	"path"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/app"
)

//go:embed assets/sites/*
var siteAssetFS embed.FS

var siteIconFiles = map[string]string{
	"baidu":   "status_baidu.png",
	"taobao":  "site_icon_02.png",
	"google":  "google.svg",
	"youtube": "site_icon_04.png",
	"netflix": "status_nf.png",
	"github":  "github.svg",
	"claude":  "claude.svg",
	"chatgpt": "chatgpt.png",
}

func siteIcon(key string) fyne.Resource {
	name, ok := siteIconFiles[key]
	if !ok {
		return theme.InfoIcon()
	}
	data, err := siteAssetFS.ReadFile(path.Join("assets/sites", name))
	if err != nil {
		return theme.InfoIcon()
	}
	return fyne.NewStaticResource(name, data)
}

var siteTileOrder = []struct{ key, label string }{
	{"baidu", "Baidu"},
	{"taobao", "Taobao"},
	{"google", "Google"},
	{"youtube", "YouTube"},
	{"netflix", "Netflix"},
	{"github", "GitHub"},
	{"claude", "Claude"},
	{"chatgpt", "ChatGPT"},
}

type siteTileUI struct {
	root  fyne.CanvasObject
	dot   *canvas.Circle
	value *canvas.Text
}

func newSiteTile(key, label string) *siteTileUI {
	icon := canvas.NewImageFromResource(siteIcon(key))
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(34, 34))
	iconBox := container.NewGridWrap(fyne.NewSize(34, 34), icon)

	dot := canvas.NewCircle(colorMuted)
	dotBox := container.NewGridWrap(fyne.NewSize(8, 8), dot)
	value := canvas.NewText("…", colorMuted)
	value.TextSize = 11
	value.TextStyle = fyne.TextStyle{Bold: true}
	value.FontSource = cjkFont
	name := canvas.NewText(label, colorMuted)
	name.TextSize = 12
	name.FontSource = cjkFont
	name.Alignment = fyne.TextAlignCenter
	status := container.NewCenter(container.NewHBox(dotBox, value))
	content := container.NewVBox(container.NewCenter(iconBox), container.NewCenter(name), status)

	bg := canvas.NewRectangle(colorPanel2)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	bg.CornerRadius = 8
	root := container.NewStack(bg, container.NewPadded(content))
	return &siteTileUI{root: root, dot: dot, value: value}
}

func (t *siteTileUI) setProbe(probe *app.SiteProbe) {
	if probe == nil {
		t.dot.FillColor = colorMuted
		t.value.Text = "…"
		t.value.Color = colorMuted
	} else if probe.OK {
		t.dot.FillColor = colorAccent
		if probe.LatencyMS >= 1000 {
			t.dot.FillColor = colorAmber
		}
		t.value.Text = time.Duration(probe.LatencyMS * int64(time.Millisecond)).Round(time.Millisecond).String()
		t.value.Color = colorText
	} else {
		t.dot.FillColor = colorRed
		t.value.Text = "不可达"
		t.value.Color = colorRed
	}
	t.dot.Refresh()
	t.value.Refresh()
}

func (ui *App) siteTilesPanel() fyne.CanvasObject {
	tiles := make(map[string]*siteTileUI, len(siteTileOrder))
	objects := make([]fyne.CanvasObject, 0, len(siteTileOrder))
	for _, item := range siteTileOrder {
		tile := newSiteTile(item.key, item.label)
		tiles[item.key] = tile
		objects = append(objects, tile.root)
	}
	status := muted("正在经当前通路检测…")
	refresh := button("重新检测", widget.LowImportance, nil)
	var running bool
	run := func() {
		if running {
			return
		}
		running = true
		status.SetText("正在经当前通路检测…")
		for _, tile := range tiles {
			tile.setProbe(nil)
		}
		go func() {
			result, err := ui.svc.ProbeSites()
			fyne.Do(func() {
				running = false
				if err != nil {
					status.SetText("检测失败：" + err.Error())
					return
				}
				for i := range result.Sites {
					if tile := tiles[result.Sites[i].Key]; tile != nil {
						tile.setProbe(&result.Sites[i])
					}
				}
				via := "直连"
				if result.Proxy {
					via = "海外经本地代理 :2080 · 国内直连"
				}
				status.SetText("自动检测完成 · " + via + " · " + result.CheckedAt.Format("15:04:05"))
			})
		}()
	}
	refresh.OnTapped = run
	run()
	header := container.NewBorder(nil, nil, status, refresh)
	grid := container.NewGridWithColumns(len(objects), objects...)
	return panel("站点连通性", container.NewVBox(header, grid, muted("点击重新检测。绿 <1s；橙 ≥1s；红不可达。")))
}
