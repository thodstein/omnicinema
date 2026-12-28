//go:build linux

package tts

import (
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/amitybell/piper-bin-linux"
)

var (
	piperAsset  = linux.Asset
	piperExe    = "piper"
	sysProcAttr *syscall.SysProcAttr
	errPlatform error
)

// applyPiperPlatformEnv adds the binary directory to LD_LIBRARY_PATH so
// libpiper.so/libonnxruntime.so.1 shipped next to piper_exe are found.
func applyPiperPlatformEnv(cmd *exec.Cmd, binDir string) {
	if cmd == nil || strings.TrimSpace(binDir) == "" {
		return
	}
	env := os.Environ()
	filtered := make([]string, 0, len(env)+1)
	existing := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "LD_LIBRARY_PATH=") {
			existing = strings.TrimPrefix(kv, "LD_LIBRARY_PATH=")
			continue
		}
		filtered = append(filtered, kv)
	}
	value := binDir
	if existing != "" {
		value = binDir + string(os.PathListSeparator) + existing
	}
	cmd.Env = append(filtered, "LD_LIBRARY_PATH="+value)
}
