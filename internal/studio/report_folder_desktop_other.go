//go:build !windows

package studio

import (
	"context"
	"os/exec"
	"runtime"
)

func configureFolderPicker(*exec.Cmd) {}

func openReportFolder(ctx context.Context, dir string) error {
	if inWSL() {
		path, err := wslReportPath(ctx, "-w", dir)
		if err != nil {
			return err
		}
		// Explorer can return 1 after successfully handing off to the desktop.
		cmd := exec.Command("explorer.exe", path)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	if runtime.GOOS == "darwin" {
		return exec.CommandContext(ctx, "open", "-b", "com.apple.finder", dir).Run()
	}
	return exec.CommandContext(ctx, "xdg-open", dir).Run()
}
