package gui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageOverview() fyne.CanvasObject {
	status := ui.status
	stateText := "等待配置节点"
	if status.NodeConfigured {
		stateText = "运行正常"
	}
	hero := container.NewVBox(
		container.NewHBox(statusDot(colorAccent), heading(stateText), chip("公司代理 → Trojan 分流", "direct")),
		body("公司代理可达时 Trojan 经 HTTP CONNECT 出站；家庭网络按模式直连；未知网络默认阻断。"),
		container.NewGridWithColumns(4,
			metric("本地代理", ":2080", "mixed · 仅本机"),
			metric("用户规则", strconv.Itoa(status.Split.Policy.Count(core.ActionProxy)+status.Split.Policy.Count(core.ActionDirect)+status.Split.Policy.Count(core.ActionBlock)), "代理 / 直连 / 拦截"),
			metric("网络模式", status.NetworkMode.Label(), "按指纹自动应用策略"),
			metric("引擎", firstNonEmpty(status.Engine, "未检测"), firstNonEmpty(status.EngineVersion, "sing-box")),
		),
	)
	heroPanel := panel("当前通路", hero)

	nodeRows := [][]string{
		{"服务器", firstNonEmpty(status.Node.Server, "尚未配置") + ":" + strconv.Itoa(status.Node.Port)},
		{"传输", firstNonEmpty(status.Node.Transport.Type, "tcp") + " " + status.Node.Transport.Path},
		{"TLS / SNI", firstNonEmpty(status.Node.TLS.ServerName, "自动")},
		{"密码", status.Node.Password},
		{"上游", upstreamSummary(status.Upstream)},
	}
	nodePanel := panel("节点详情", dataTable([]string{"字段", "值"}, nodeRows))

	proxyCount := status.Split.Policy.Count(core.ActionProxy)
	directCount := status.Split.Policy.Count(core.ActionDirect)
	blockCount := status.Split.Policy.Count(core.ActionBlock)
	rulePanel := panel("用户策略概览", container.NewVBox(
		dataTable([]string{"动作", "数量"}, [][]string{
			{"代理", strconv.Itoa(proxyCount)},
			{"直连", strconv.Itoa(directCount)},
			{"拦截", strconv.Itoa(blockCount)},
		}),
		muted("模式："+status.Split.Mode.Label()+" · 数据源 "+strconv.Itoa(status.Sources.Ready())+"/"+strconv.Itoa(status.Sources.Total())+" 就绪"),
		button("管理规则", widget.MediumImportance, func() { ui.showPage("rules") }),
	))

	bridgePanel := panel("自动网络识别", container.NewVBox(
		kv("当前模式", status.NetworkMode.Label(),
			"公司代理", upstreamSummary(status.Upstream),
			"信任网络", strconv.Itoa(len(status.Bridge.Trusted[core.NetworkHome]))+" 家庭 · "+strconv.Itoa(len(status.Bridge.Trusted[core.NetworkHotel]))+" 酒店"),
		button("配置网络策略", widget.MediumImportance, func() { ui.showPage("bridge") }),
	))

	actions := container.NewHBox(
		button("测试节点", widget.MediumImportance, func() {
			result, err := ui.svc.TestNode()
			if err != nil {
				ui.err("节点测试失败", err)
				return
			}
			ui.showOutput("节点测试", fmt.Sprintf("engine: %s\nok: %v\nconfig: %s\n\n%s", result.Engine, result.OK, result.ConfigPath, result.Output))
		}),
		button("保存并应用", widget.HighImportance, func() {
			result, err := ui.svc.Apply()
			if err != nil {
				ui.err("应用失败", err)
				return
			}
			ui.info("已应用", result.Message)
			ui.refresh()
		}),
	)
	return container.NewVBox(
		heroPanel,
		actions,
		container.NewGridWithColumns(2, nodePanel, rulePanel),
		bridgePanel,
	)
}

func (ui *App) pageNode() fyne.CanvasObject {
	status := ui.status
	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder("trojan://password@example.com:443?type=ws&path=%2Fws#name")

	server := widget.NewEntry()
	server.SetText(status.Node.Server)
	port := widget.NewEntry()
	if status.Node.Port > 0 {
		port.SetText(strconv.Itoa(status.Node.Port))
	}
	password := widget.NewPasswordEntry()
	password.SetPlaceHolder("留空保留当前密码")
	transport := widget.NewSelect([]string{"tcp", "ws", "grpc", "httpupgrade", "http"}, nil)
	transport.SetSelected(firstNonEmpty(status.Node.Transport.Type, "tcp"))
	host := widget.NewEntry()
	host.SetText(status.Node.Transport.Host)
	path := widget.NewEntry()
	path.SetText(status.Node.Transport.Path)
	sni := widget.NewEntry()
	sni.SetText(status.Node.TLS.ServerName)
	fingerprint := widget.NewSelect([]string{"none", "chrome", "firefox", "safari", "randomized"}, nil)
	fingerprint.SetSelected(firstNonEmpty(status.Node.TLS.Fingerprint, "none"))

	importBtn := button("解析并测试", widget.HighImportance, func() {
		view, err := ui.svc.ImportNode(strings.TrimSpace(urlEntry.Text))
		if err != nil {
			ui.err("导入失败", err)
			return
		}
		ui.info("导入成功", "节点："+firstNonEmpty(view.Name, view.Server)+"\n保存前请执行测试。")
		ui.refresh()
	})
	importPanel := panel("从 trojan:// 链接导入", container.NewVBox(
		field("节点链接", urlEntry),
		importBtn,
		muted("凭据只在本机处理；拒绝关闭证书校验的链接。"),
	))

	form := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("服务器", server),
			widget.NewFormItem("端口", port),
			widget.NewFormItem("密码", password),
			widget.NewFormItem("传输", transport),
			widget.NewFormItem("Host", host),
			widget.NewFormItem("路径", path),
			widget.NewFormItem("TLS SNI", sni),
			widget.NewFormItem("指纹", fingerprint),
		),
	)
	manualPanel := panel("手动配置", container.NewVBox(form, container.NewHBox(
		button("测试并保存", widget.HighImportance, func() {
			portValue, _ := strconv.Atoi(strings.TrimSpace(port.Text))
			node := core.Node{
				Name:     firstNonEmpty(status.Node.Name, server.Text),
				Server:   strings.TrimSpace(server.Text),
				Port:     portValue,
				Password: password.Text,
				Transport: core.Transport{
					Type: transport.Selected, Host: strings.TrimSpace(host.Text),
					Path: strings.TrimSpace(path.Text),
				},
				TLS: core.TLS{
					ServerName:  strings.TrimSpace(sni.Text),
					Fingerprint: fingerprint.Selected,
				},
			}
			if _, err := ui.svc.SaveNode(node); err != nil {
				ui.err("保存节点失败", err)
				return
			}
			result, err := ui.svc.TestNode()
			if err != nil {
				ui.err("节点测试失败", err)
				return
			}
			ui.showOutput("保存并测试", fmt.Sprintf("ok: %v\nengine: %s\nconfig: %s\n\n%s", result.OK, result.Engine, result.ConfigPath, result.Output))
			ui.refresh()
		}),
		button("恢复已保存值", widget.LowImportance, ui.refresh),
	)))

	upstreamPanel := panel("上游出口", container.NewVBox(
		kv("模式", status.Upstream.Mode, "地址", upstreamSummary(status.Upstream), "说明", "公司代理同时供 Trojan detour 与桥接探活使用。"),
		button("配置上游出口", widget.MediumImportance, func() { ui.showPage("bridge") }),
	))

	testPanel := panel("连接测试", container.NewVBox(
		body("测试会生成运行配置并调用引擎检查；不会启动服务或修改系统。"),
		button("运行测试", widget.HighImportance, func() {
			result, err := ui.svc.TestNode()
			if err != nil {
				ui.err("测试失败", err)
				return
			}
			ui.showOutput("引擎检查", fmt.Sprintf("ok: %v\nengine: %s\nconfig: %s\n\n%s", result.OK, result.Engine, result.ConfigPath, result.Output))
		}),
	))
	return container.NewVBox(
		container.NewGridWithColumns(2, importPanel, testPanel),
		container.NewGridWithColumns(2, manualPanel, upstreamPanel),
	)
}

func metric(label, value, detail string) fyne.CanvasObject {
	return panel("", container.NewVBox(
		muted(label),
		heading(value),
		muted(detail),
	))
}

func upstreamSummary(up core.Upstream) string {
	if up.Host == "" || up.Port == 0 {
		return "直连"
	}
	return up.Host + ":" + strconv.Itoa(up.Port)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
