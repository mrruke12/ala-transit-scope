//go:build bindings || dev

package main

import "os"

// A filesystem enables Wails to forward development assets to Vite.
var frontendAssets = os.DirFS("frontend/dist")
