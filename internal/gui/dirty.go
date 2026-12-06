package gui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

func (ui *App) markDirty(scope string) {
	if scope == "" {
		return
	}
	if ui.dirty == nil {
		ui.dirty = make(map[string]struct{})
	}
	if _, ok := ui.dirty[scope]; ok {
		return
	}
	ui.dirty[scope] = struct{}{}
	ui.refreshChrome()
}

func (ui *App) clearDirty(scope string) {
	if _, ok := ui.dirty[scope]; !ok {
		return
	}
	delete(ui.dirty, scope)
	ui.refreshChrome()
}

func (ui *App) clearPageDirty(page string) {
	cleared := false
	for scope := range ui.dirty {
		if dirtyPage(scope) == page {
			delete(ui.dirty, scope)
			cleared = true
		}
	}
	if cleared {
		ui.refreshChrome()
	}
}

func (ui *App) pageDirty(page string) bool {
	for scope := range ui.dirty {
		if dirtyPage(scope) == page {
			return true
		}
	}
	return false
}

func (ui *App) anyDirty() bool { return len(ui.dirty) > 0 }

// dirtyPage maps "rules.policy" to "rules"; page-level scopes stay as-is.
func dirtyPage(scope string) string {
	if index := strings.IndexByte(scope, '.'); index >= 0 {
		return scope[:index]
	}
	return scope
}

// watch marks a scope dirty when one of the controls changes. It must run
// after the initial values are set, because Fyne setters call OnChanged.
func (ui *App) watch(scope string, controls ...fyne.CanvasObject) {
	for _, object := range controls {
		switch control := object.(type) {
		case *widget.Entry:
			previous := control.OnChanged
			control.OnChanged = func(value string) {
				ui.markDirty(scope)
				if previous != nil {
					previous(value)
				}
			}
		case *widget.Check:
			previous := control.OnChanged
			control.OnChanged = func(checked bool) {
				ui.markDirty(scope)
				if previous != nil {
					previous(checked)
				}
			}
		case *widget.Select:
			previous := control.OnChanged
			control.OnChanged = func(value string) {
				ui.markDirty(scope)
				if previous != nil {
					previous(value)
				}
			}
		}
	}
}
