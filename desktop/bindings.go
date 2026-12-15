//go:build bindings

package main

import (
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
)

// Generate bindings without touching user data or acquiring the instance mutex.
func main() {
	if err := wails.Run(&options.App{Bind: []interface{}{NewApp()}}); err != nil {
		panic(err)
	}
}
