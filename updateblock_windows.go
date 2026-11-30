//go:build windows

package main

import (
	"strings"

	"golang.org/x/sys/windows"
)

func showUpdateInProgress(version string) {
	text := "AlceaMesh обновляется"
	if target := strings.TrimSpace(version); target != "" {
		text += " до версии " + target
	}
	text += ".\n\nУстановщик уже работает: приложение откроется автоматически, когда обновление закончится. Подождите несколько секунд."

	caption, err := windows.UTF16PtrFromString("AlceaMesh")
	if err != nil {
		return
	}
	body, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(0, body, caption, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
}
