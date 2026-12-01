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
	logPanel := panel("运行日志", container.NewVBox(
		muted("journalctl -u causeway.service -f"),
		mono("10:41:26  node.test            PASS  87ms", 12),
		mono("10:38:12  bridge.switch        office", 12),
		mono("10:32:44  rules.apply          144 entries", 12),
		mono("09:15:03  recover              clean", 12),
	))
	actions := container.NewHBox(
		button("重启服务", widget.MediumImportance, func() {
			if err := ui.svc.RestartService("causeway.service"); err != nil {
				ui.err("重启失败", err)
				return
			}
			ui.info("已重启", "causeway.service 已重启。")
			ui.refresh()
		}),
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
