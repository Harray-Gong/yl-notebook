package main

import (
	"embed"
	"log"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()
	theme := windows.SystemDefault
	switch app.Prefs()["theme"] {
	case "dark":
		theme = windows.Dark
	case "light":
		theme = windows.Light
	}
	err := wails.Run(&options.App{
		Title:     "YL 笔记",
		Width:     1180,
		Height:    760,
		MinWidth:  860,
		MinHeight: 560,
		// Windows 上由前端绘制苹果风格的标题栏；macOS 用系统原生的红绿灯按钮。
		Frameless:        runtime.GOOS == "windows",
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "ylnotebook-6f1f7c1e-" + app.instanceTag(),
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.show() },
		},
		Bind: []any{app},
		Windows: &windows.Options{
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         windows.Acrylic,
			Theme:                theme,
			WebviewUserDataPath:  filepath.Join(app.home, "webview"),
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
