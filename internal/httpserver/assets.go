package httpserver

import (
	"embed"
	"io/fs"
)

// Embedded by the release Docker build after the manager UI production build.
//
//go:embed assets/*
var embeddedAssets embed.FS

func managerAssets() fs.FS {
	assets, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		panic(err)
	}
	return assets
}
