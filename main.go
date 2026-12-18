package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/mrruke12/ala-transit-scope/internal/desktop"
	"github.com/mrruke12/ala-transit-scope/internal/tiles"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func main() {
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		log.Fatal(err)
	}
	tileServer, err := tiles.New(filepath.Join(cacheRoot, "AlmatyTransitScope", "tiles"))
	if err != nil {
		log.Fatal(err)
	}
	session := desktop.NewSession(os.Getenv("ALMATY_DATA_DIR"), func(ctx context.Context, name string, payload any) {
		runtime.EventsEmit(ctx, name, payload)
	})
	if err := wails.Run(&options.App{
		Title: "Almaty Transit Scope Analyzer", Width: 820, Height: 760, MinWidth: 550, MinHeight: 480,
		AssetServer: &assetserver.Options{Assets: frontendAssets, Middleware: tileServer.Middleware},
		OnStartup:   session.Startup,
		OnDomReady:  session.DOMReady,
		OnBeforeClose: func(ctx context.Context) bool {
			session.Shutdown(ctx)
			return false
		},
		OnShutdown: session.Shutdown,
		Bind:       []any{session.API},
	}); err != nil {
		log.Fatal(err)
	}
}
