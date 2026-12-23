package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	knooo "github.com/xiejun23/Knooo"
	"github.com/xiejun23/Knooo/internal/mcp"
	"github.com/xiejun23/Knooo/internal/sessions"
	"github.com/xiejun23/Knooo/internal/studio"
	"github.com/xiejun23/Knooo/internal/update"
)

//go:embed config.json
var startupConfig []byte

var assets = knooo.Assets

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		runHook(os.Args[2:], os.Stdin, os.Stdout)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if runtime.GOOS == "windows" && os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(128 << 20)
		}
		if err := runMCP(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	var config struct {
		Host string `json:"host"`
		Port uint16 `json:"port"`
	}
	if err := json.Unmarshal(startupConfig, &config); err != nil {
		log.Fatalf("读取启动配置 config.json：%v", err)
	}
	if config.Port == 0 {
		log.Fatal("config.json 的 port 必须在 1 到 65535 之间")
	}
	defaultAddress := net.JoinHostPort(config.Host, strconv.Itoa(int(config.Port)))
	listen := flag.String("listen", "", "Override the configured loopback address ("+defaultAddress+")")
	noOpen := flag.Bool("no-open", false, "Do not open the interface automatically")
	demo := flag.Bool("demo", false, "Use isolated example data")
	data := flag.String("data", "", "Application data directory")
	tray := flag.Bool("tray", false, "Start in the Windows notification area")
	flag.Parse()
	if runtime.GOOS == "windows" && os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(128 << 20)
	}
	if *noOpen {
		attachHeadlessConsole()
	}
	if err := run(defaultAddress, *listen, *data, *noOpen, *demo, *tray); err != nil {
		if !*noOpen {
			showDesktopError(err)
		}
		log.Fatal(err)
	}
}

func run(defaultAddress, listen, data string, noOpen, demo, tray bool) error {
	canInstall := !demo && !noOpen && listen == "" && data == ""
	var desktop *desktopHost
	if !noOpen {
		var err error
		desktop, err = newDesktopHost(canInstall, tray)
		if err != nil || desktop == nil {
			return err
		}
		defer desktop.close()
	}
	listener, err := listenLocal(defaultAddress, listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if data == "" && !demo {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		data = filepath.Join(dir, "Knooo")
	}
	a, err := studio.New(sessions.New(home), data, demo)
	if err != nil {
		return err
	}
	defer a.Close()
	ui, err := fs.Sub(knooo.Assets, "ui/dist")
	if err != nil {
		return err
	}
	addr := listener.Addr().String()
	token := rand.Text()
	url := "http://" + addr + "/#open=" + token
	changelog, _ := knooo.Assets.ReadFile("CHANGELOG.md")
	stop := make(chan struct{})
	shutdown := sync.OnceFunc(func() { close(stop) })
	version := strings.TrimSpace(knooo.Version)
	updates := update.Handler(version, !demo, canInstall, shutdown)
	server := &http.Server{
		Handler:           a.Handler(addr, token, http.FileServer(http.FS(ui)), version, string(changelog), updates, desktop.topmost),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	fmt.Println(url)
	served := make(chan error, 1)
	go func() {
		served <- server.Serve(listener)
		shutdown()
	}()
	if desktop != nil {
		// AppKit runs its event loop on the process's original main thread.
		err = desktop.run(url, data, stop)
	} else {
		<-stop
	}
	shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("关闭 Knooo 服务：%v", err)
		_ = server.Close()
	}
	if serveErr := <-served; !errors.Is(serveErr, http.ErrServerClosed) {
		err = errors.Join(err, serveErr)
	}
	return err
}

func listenLocal(defaultAddress, override string) (net.Listener, error) {
	address := defaultAddress
	if override != "" {
		address = override
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return nil, fmt.Errorf("监听地址必须使用 127.0.0.1:<端口>，收到 %q", address)
	}
	listener, err := net.Listen("tcp4", address)
	if err == nil || override != "" {
		return listener, err
	}
	log.Printf("无法监听默认地址 %s，改用系统分配的本机端口：%v", address, err)
	return net.Listen("tcp4", net.JoinHostPort(host, "0"))
}

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	data := fs.String("data", "", "Application data directory")
	demo := fs.Bool("demo", false, "Use isolated example data")
	refresh := fs.Bool("refresh", false, "Scan local agent sessions before serving")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := studio.OpenMemoryStore("", *data, *demo)
	if err != nil {
		return err
	}
	defer store.Close()
	if *refresh && !*demo {
		if err := store.Sync(ctx, true); err != nil {
			return err
		}
	}
	server := mcp.NewServer(store, strings.TrimSpace(knooo.Version))
	return server.ServeStdio(ctx, os.Stdin, os.Stdout)
}
