package gui

import (
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func (ui *App) pageDiagnostics() fyne.CanvasObject {
	status := ui.status
	rows := [][]string{
		{"版本", firstNonEmpty(status.Version, "unknown"), "build " + firstNonEmpty(status.Build, "dev")},
		{"引擎", firstNonEmpty(status.Engine, "未检测"), firstNonEmpty(status.EngineVersion, "—")},
		{"配置", status.ConfigPath, ""},
		{"运行配置", status.RuntimePath, ""},
		{"平台", status.Platform, ""},
	}
	for _, service := range status.Services {
		state := service.Active
		if state == "" {
			state = "unknown"
		}
		rows = append(rows, []string{service.Name, state, service.Enabled})
	}
	servicesPanel := panel("系统服务", dataTable([]string{"对象", "状态", "开机启动"}, rows))
	logText := widget.NewLabel("正在读取 causeway.service 日志…")
	logText.Wrapping = fyne.TextWrapWord
	logText.Importance = widget.LowImportance
	logScroll := container.NewVScroll(logText)
	logScroll.SetMinSize(fyne.NewSize(720, 220))
	logPanel := panel("运行日志", container.NewVBox(
		muted("journalctl -u causeway.service -n 80 --no-pager"),
		logScroll,
	))
	spawn(func() {
		text, err := ui.svc.Logs(80)
		if err != nil {
			text = "无法读取日志：" + err.Error()
		}
		if text == "" {
			text = "暂无 causeway.service 日志。"
		}
		fyne.Do(func() {
			logText.SetText(text)
			logScroll.ScrollToBottom()
		})
	})
	restart := button("重启服务", widget.MediumImportance, nil)
	restart.OnTapped = func() {
		ui.confirm("重启 causeway.service", "重启期间本机经节点的连接会中断几秒，DNS 接管会先恢复再重新接管。确定重启？", "重启", func() {
			ui.background(restart, func() func() {
				err := ui.svc.RestartService("causeway.service")
				return func() {
					ui.invalidatePathResults()
					ui.refresh()
					if err != nil {
						ui.err("重启失败", err)
						return
					}
					ui.info("已重启", "causeway.service 已重启。")
				}
			})
		})
	}
	actions := container.NewHBox(
		restart,
		button("导出诊断", widget.MediumImportance, func() {
			ui.showOutput("诊断摘要", "config: "+status.ConfigPath+"\nruntime: "+status.RuntimePath+"\nengine: "+status.Engine+"\nsources: "+strconv.Itoa(status.Sources.Ready())+"/"+strconv.Itoa(status.Sources.Total()))
		}),
	)
	return container.NewVBox(
		servicesPanel,
		actions,
		logPanel,
	)
}
