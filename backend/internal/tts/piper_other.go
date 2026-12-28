//go:build !windows && !linux

package tts

import (
	"errors"
	"io/fs"
	"os/exec"
	"syscall"

	asset "github.com/amitybell/piper-asset"
)

var (
	piperAsset  = asset.Asset{Name: "unsupported", FS: fs.FS(nil)}
	piperExe    = "piper"
	sysProcAttr *syscall.SysProcAttr
	errPlatform = errors.New("Piper TTS поддерживается только на Windows и Linux")
)

func applyPiperPlatformEnv(_ *exec.Cmd, _ string) {}
