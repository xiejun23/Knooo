package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenReportDirectoryUsesSavedFolder(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("uses a shell stand-in for the desktop file manager")
	}
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	t.Setenv("WSL_DISTRO_NAME", "")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	manager, args := "xdg-open", `[ "$#" = 1 ] && [ "$1" = "$REPORT_FOLDER" ]`
	if runtime.GOOS == "darwin" {
		manager, args = "open", `[ "$#" = 3 ] && [ "$1" = -b ] && [ "$2" = com.apple.finder ] && [ "$3" = "$REPORT_FOLDER" ]`
	}
	if err := os.WriteFile(filepath.Join(bin, manager), []byte("#!/bin/sh\n"+args+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "报告 & 草稿")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	reviewTestRequest(t, a, "POST", "/api/report/directory", backupTestJSON(t, map[string]string{"path": dir}))
	t.Setenv("REPORT_FOLDER", dir)
	const endpoint = "/api/report/directory/open"
	reviewTestRequest(t, a, "POST", endpoint, `{"path":"/ignore-unsaved-input"}`)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	a.routes(http.NotFoundHandler(), "", "").ServeHTTP(w, httptest.NewRequest("POST", endpoint, nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("saved path replaced by a file: got HTTP %d", w.Code)
	}
}

func TestReportFolderPickerSelectionAndCancel(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("test uses stand-ins for the Linux desktop and WSL commands")
	}
	ctx := context.Background()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("WSL_DISTRO_NAME", "")
	install := func(name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	start := filepath.Join(t.TempDir(), "报告 草稿")
	t.Setenv("FOLDER", start)
	install("zenity", `[ "$4" = "--filename=$FOLDER/" ] || exit 2
printf '%s\n' "$FOLDER"`)
	if got, err := chooseReportFolder(ctx, start); err != nil || got != start {
		t.Fatalf("selected path = %q, %v", got, err)
	}
	install("zenity", "exit 1")
	if got, err := chooseReportFolder(ctx, start); err != nil || got != "" {
		t.Fatalf("canceled selection = %q, %v", got, err)
	}
	install("zenity", "echo 'display unavailable' >&2; exit 1")
	if _, err := chooseReportFolder(ctx, start); err == nil {
		t.Fatal("failed to open the native dialog but returned success")
	}

	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	const hostFolder = `D:\归档\测试 报告`
	t.Setenv("HOST_FOLDER", hostFolder)
	install("wslpath", `case "$1:$2" in
		"-w:$FOLDER") printf '%s\n' "$HOST_FOLDER";;
		"-u:$HOST_FOLDER") printf '%s\n' "$FOLDER";;
		*) exit 2;;
	esac`)
	install("powershell.exe", `IFS= read -r start
[ "$start" = "$HOST_FOLDER" ] || exit 2
printf '%s\r\n' "$HOST_FOLDER"`)
	got, err := chooseReportFolder(ctx, start)
	if err != nil || got != start || reportDirectoryReply(ctx, got)["displayPath"] != hostFolder {
		t.Fatalf("WSL folder did not round-trip through the Windows dialog: %q, %v", got, err)
	}
}
