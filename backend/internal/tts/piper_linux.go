//go:build linux

package tts

import (
	"syscall"

	"github.com/amitybell/piper-bin-linux"
)

var (
	piperAsset  = linux.Asset
	piperExe    = "piper"
	sysProcAttr *syscall.SysProcAttr
	errPlatform error
)
