//go:build windows

package tts

import (
	"syscall"

	"github.com/amitybell/piper-bin-windows"
)

var (
	piperAsset = windows.Asset
	piperExe   = "piper.exe"

	sysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	errPlatform error
)
