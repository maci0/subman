//go:build !cgo

package main

import (
	"io/fs"

	"github.com/maci0/subman/internal/app"
	"github.com/maci0/subman/internal/window"
)

// openWindow shows the window. Quitting ends the process.
func openWindow(a *app.App) error {
	page, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return err
	}
	w, err := window.New(window.Options{
		Title:      "subman",
		Width:      windowWidth,
		Height:     windowHeight,
		MinWidth:   windowMinWidth,
		MinHeight:  windowMinHeight,
		Background: background(),
		Assets:     page,
		Target:     a,
		Methods:    app.WindowMethods,
	})
	if err != nil {
		return err
	}
	app.Attach(a, w)
	w.Run()
	return nil
}
