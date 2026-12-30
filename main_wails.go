//go:build !darwin || cgo

package main

import (
	"context"

	"github.com/maci0/subman/internal/app"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// openWindow shows the window and returns when it is closed.
func openWindow(a *app.App) error {
	c := background()
	return wails.Run(&options.App{
		Title:     "subman",
		Width:     windowWidth,
		Height:    windowHeight,
		MinWidth:  windowMinWidth,
		MinHeight: windowMinHeight,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: c.R, G: c.G, B: c.B, A: c.A},
		OnStartup:        func(ctx context.Context) { app.Attach(a, wailsWindow{ctx}) },
		Bind:             []any{a},
		Linux: &linux.Options{
			ProgramName: "subman",
		},
	})
}

// wailsWindow is the app.Window that Wails provides, reached by its context.
type wailsWindow struct{ ctx context.Context }

func (w wailsWindow) OpenFile(title, dir string) (string, error) {
	return runtime.OpenFileDialog(w.ctx, runtime.OpenDialogOptions{
		Title: title, DefaultDirectory: dir, ShowHiddenFiles: true,
	})
}

func (w wailsWindow) Emit(event string, data any) { runtime.EventsEmit(w.ctx, event, data) }

func (w wailsWindow) OpenURL(url string) { runtime.BrowserOpenURL(w.ctx, url) }
