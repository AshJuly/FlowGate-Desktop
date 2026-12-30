package main

import (
	"embed"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"FlowGateDesktop/internal/config"
)

//go:embed all:frontend/dist
var assets embed.FS

func hasFlag(flag string) bool {
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(strings.TrimSpace(arg), flag) {
			return true
		}
	}
	return false
}

const appSingleInstanceID = "FlowGate-Desktop-Win64-SingleInstance-7c91e2a4"

func main() {
	// Acquire single-instance lock BEFORE config loading or startup crash recovery runs
	// so a second launch wakes the existing window and exits without touching config/proxy.
	releaseLock, alreadyRunning := acquireEarlySingleInstance(appSingleInstanceID)
	if alreadyRunning {
		return
	}
	defer releaseLock()

	startHidden := hasFlag("--autostart")
	app := NewApp()

	isDark := app.InitialEffectiveDark()
	bg := &options.RGBA{R: 242, G: 245, B: 249, A: 255}
	if isDark {
		bg = &options.RGBA{R: 16, G: 23, B: 38, A: 255}
	}

	winTheme := windows.SystemDefault
	switch app.InitialTheme() {
	case config.ThemeDark:
		winTheme = windows.Dark
	case config.ThemeLight:
		winTheme = windows.Light
	}

	err := wails.Run(&options.App{
		Title:       "FlowGate · Windows 应用分流客户端",
		Width:       1140,
		Height:      760,
		MinWidth:    940,
		MinHeight:   640,
		StartHidden: startHidden,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: bg,
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: appSingleInstanceID,
			OnSecondInstanceLaunch: func(secondInstanceData options.SecondInstanceData) {
				app.ShowMainWindow()
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                winTheme,
		},
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
