package studio

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed report_folder_windows.ps1
var windowsFolderPicker string

func inWSL() bool {
	return runtime.GOOS == "linux" && os.Getenv("WSL_DISTRO_NAME") != ""
}

func wslReportPath(ctx context.Context, direction, path string) (string, error) {
	out, err := exec.CommandContext(ctx, "wslpath", direction, path).Output()
	return strings.TrimRight(string(out), "\r\n"), err
}

func localReportPath(ctx context.Context, path string) (string, error) {
	if inWSL() && (strings.HasPrefix(path, `\\`) || len(path) >= 3 && path[1] == ':' && (path[2] == '\\' || path[2] == '/')) {
		return wslReportPath(ctx, "-u", path)
	}
	return path, nil
}

func reportDirectoryReply(ctx context.Context, path string) map[string]string {
	result := map[string]string{"path": path}
	if inWSL() && path != "" {
		if display, err := wslReportPath(ctx, "-w", path); err == nil {
			result["displayPath"] = display
		}
	}
	return result
}

func (a *app) openReportDirectory(w http.ResponseWriter, r *http.Request) {
	if a.demo || a.data == "" {
		http.Error(w, "此工作区使用临时报告存储", http.StatusConflict)
		return
	}
	ctx := r.Context()
	dir, err := a.reportFolder(ctx, a.db)
	if err != nil {
		http.Error(w, "无法读取报告目录", http.StatusInternalServerError)
		return
	}
	info, err := os.Stat(dir)
	if err != nil || !filepath.IsAbs(dir) || !info.IsDir() {
		http.Error(w, "保存位置不可用，请重新选择文件夹。", http.StatusConflict)
		return
	}
	if err := openReportFolder(ctx, dir); err != nil {
		http.Error(w, "无法打开系统文件管理器，可复制保存位置手动打开。", http.StatusServiceUnavailable)
		return
	}
	jsonReply(w, true)
}

func (a *app) pickReportDirectory(w http.ResponseWriter, r *http.Request) {
	if a.demo || a.data == "" {
		http.Error(w, "此工作区使用临时报告存储", http.StatusConflict)
		return
	}
	var req struct{ Path string }
	if !decode(w, r, &req) {
		return
	}
	if !a.folderPicker.TryLock() {
		http.Error(w, "已有文件夹选择窗口打开", http.StatusConflict)
		return
	}
	defer a.folderPicker.Unlock()
	ctx := r.Context()
	start, _ := localReportPath(ctx, req.Path)
	if !filepath.IsAbs(start) {
		start = ""
	} else if info, err := os.Stat(start); err != nil || !info.IsDir() {
		start = ""
	}
	path, err := chooseReportFolder(ctx, start)
	if err != nil {
		http.Error(w, "无法打开系统文件夹选择器，可直接输入完整路径。", http.StatusServiceUnavailable)
		return
	}
	jsonReply(w, reportDirectoryReply(ctx, path))
}

func chooseReportFolder(ctx context.Context, start string) (string, error) {
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows" || inWSL():
		if inWSL() && start != "" {
			start, _ = wslReportPath(ctx, "-w", start)
		}
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-WindowStyle", "Hidden", "-Command", windowsFolderPicker)
		configureFolderPicker(cmd)
		cmd.Stdin = strings.NewReader(start)
	case runtime.GOOS == "darwin":
		const script = `on run argv
try
 if item 1 of argv is "" then
  set chosen to choose folder with prompt "选择工作报告文件夹"
 else
  set chosen to choose folder with prompt "选择工作报告文件夹" default location (POSIX file (item 1 of argv))
 end if
 return POSIX path of chosen
on error number -128
 return ""
end try
end run`
		cmd = exec.CommandContext(ctx, "osascript", "-e", script, "--", start)
	default:
		if bin, err := exec.LookPath("zenity"); err == nil {
			cmd = exec.CommandContext(ctx, bin, "--file-selection", "--directory", "--title=选择工作报告文件夹")
			if start != "" {
				cmd.Args = append(cmd.Args, "--filename="+start+"/")
			}
		} else {
			cmd = exec.CommandContext(ctx, "kdialog", "--title", "选择工作报告文件夹", "--getexistingdirectory", start)
		}
	}
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		// Both Linux dialogs return 1 with no diagnostic when dismissed.
		if runtime.GOOS == "linux" && !inWSL() && errors.As(err, &exit) && exit.ExitCode() == 1 && len(exit.Stderr) == 0 {
			return "", nil
		}
		return "", err
	}
	path := strings.TrimRight(string(out), "\r\n")
	if path == "" {
		return "", nil
	}
	path, err = localReportPath(ctx, path)
	if err != nil || !filepath.IsAbs(path) {
		return "", errors.New("invalid folder returned by system picker")
	}
	return filepath.Clean(path), nil
}
