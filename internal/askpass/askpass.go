package askpass

import (
	"fmt"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func Run() (string, error) {
	app := fyneapp.NewWithID("io.github.robinhoo1973.causeway.askpass")
	win := app.NewWindow("Causeway — 管理员授权")
	win.Resize(fyne.NewSize(460, 190))
	password := widget.NewPasswordEntry()
	password.SetPlaceHolder("输入系统密码")
	result := ""
	cancelled := false
	submit := func() {
		result = password.Text
		win.Close()
	}
	password.OnSubmitted = func(string) { submit() }
	form := widget.NewForm(widget.NewFormItem("系统密码", password))
	buttons := container.NewHBox(
		widget.NewButton("取消", func() {
			cancelled = true
			win.Close()
		}),
		widget.NewButton("授权", submit),
	)
	body := container.NewVBox(
		widget.NewLabel("执行系统级操作需要管理员权限。密码仅交给 sudo，不会保存。"),
		form,
		buttons,
	)
	win.SetContent(container.NewPadded(body))
	win.SetOnClosed(func() { cancelled = true })
	win.CenterOnScreen()
	win.Canvas().Focus(password)
	win.ShowAndRun()
	if cancelled && result == "" {
		return "", fmt.Errorf("授权已取消")
	}
	if result == "" {
		return "", fmt.Errorf("密码为空")
	}
	return result, nil
}
