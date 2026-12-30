//go:build windows

package i18n

import "golang.org/x/sys/windows"

// detectOS uses the Windows user UI language (LANG is usually unset there).
func detectOS() Lang {
	langs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err == nil && len(langs) > 0 && len(langs[0]) >= 2 && langs[0][:2] == "zh" {
		return ZH
	}
	return EN
}
