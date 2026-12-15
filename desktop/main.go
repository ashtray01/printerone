//go:build !bindings

package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/ashtray01/printerone/internal/instance"
	"github.com/ashtray01/printerone/internal/update"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winopts "github.com/wailsapp/wails/v2/pkg/options/windows"
	"golang.org/x/sys/windows"
)

//go:embed all:frontend/dist build/windows/icon.ico
var assets embed.FS

func main() {
	app := NewApp()
	fileLog, err := openSessionLog()
	if err != nil {
		fileLog, err = openSessionLogIn(filepath.Join(os.TempDir(), "PrinterOne", "logs"), time.Now())
	}
	if err != nil {
		showFailure(err)
		return
	}
	app.fileLog = fileLog
	defer app.closeSessionLog()
	log.SetOutput(fileLog.file)
	if err := debug.SetCrashOutput(fileLog.file, debug.CrashOptions{}); err != nil {
		log.Print(err)
	}
	log.Printf("PrinterOne %s, PID %d, Windows %v", update.Version, os.Getpid(), windows.RtlGetVersion().BuildNumber)
	defer func() {
		if cause := recover(); cause != nil {
			log.Printf("panic: %v\n%s", cause, debug.Stack())
			showFailure(fmt.Errorf("%v\n%s", cause, fileLog.path))
		}
	}()
	guard, err := instance.Acquire()
	if errors.Is(err, instance.ErrAlreadyRunning) {
		log.Print(err)
		showAlreadyRunning()
		return
	}
	if err != nil {
		showFailure(err)
		return
	}
	defer guard.Close()

	defer update.Finish()
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	profile := filepath.Join(base, "PrinterOne", "WebView2")
	if err := os.MkdirAll(profile, 0700); err != nil {
		log.Print(err)
		profile, err = os.MkdirTemp("", "PrinterOne-WebView2-")
		if err != nil {
			showFailure(err)
			return
		}
	}
	log.Print("Starting Wails, WebView2 profile: ", profile)
	var ready sync.Once
	timer := time.AfterFunc(25*time.Second, func() {
		showFailure(fmt.Errorf("Интерфейс не загрузился за 25 секунд. Журнал запуска:\n%s", fileLog.path))
	})
	defer timer.Stop()

	// Create application with options
	err = wails.Run(&options.App{
		Logger:             logger.NewFileLogger(fileLog.path),
		LogLevelProduction: logger.INFO,
		Windows:            &winopts.Options{WebviewUserDataPath: profile, WebviewGpuIsDisabled: true},
		Title:              "PrinterOne — Network Print Server",
		Width:              1080,
		Height:             720,
		MinWidth:           900,
		MinHeight:          620,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1},
		OnStartup:        app.startup,
		OnDomReady: func(_ context.Context) {
			ready.Do(func() {
				timer.Stop()
				app.addLog("[INFO] WebView2 DOM ready")

			})
		},
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		showFailure(err)
	}
}

func showFailure(err error) {
	log.Print(err)
	text, _ := windows.UTF16PtrFromString(err.Error())
	title, _ := windows.UTF16PtrFromString("PrinterOne — ошибка запуска")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}

func showAlreadyRunning() {
	text, _ := windows.UTF16PtrFromString("Приложение уже запущено.")
	title, _ := windows.UTF16PtrFromString("PrinterOne")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONINFORMATION)
	_, _ = os.Stdout.WriteString("Приложение уже запущено.\n")
}
