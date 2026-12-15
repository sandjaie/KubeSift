/*
Purpose: Check the macOS Settings command without launching a window.
Used by: Desktop tests.
Responsibilities: Preserve the surrounding menu and check that Settings has no shortcut.
Important: Use synthetic menu entries to avoid native application startup.
*/
package desktop

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"testing"
)

func TestSettingsMenu(t *testing.T) {
	menu := application.NewMenu()
	about := menu.Add("About KubeSift")
	menu.AddSeparator()
	services := menu.Add("Services")
	addSettings(menu, func() {})
	item := menu.FindByLabel("Settings…")
	if item == nil || menu.ItemAt(0) != about || menu.ItemAt(2) != item || menu.ItemAt(4) != services {
		t.Fatal("expected Settings between About and Services")
	}
	if got := item.GetAccelerator(); got != "" {
		t.Fatalf("shortcut %q", got)
	}
}
