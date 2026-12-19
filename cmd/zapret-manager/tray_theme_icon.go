package main

import "github.com/zapretmanager/zmwin/internal/app"

func trayClassicPNG(accent string, size int) ([]byte, error) {
	return app.ClassicIconPNG(accent, size)
}
