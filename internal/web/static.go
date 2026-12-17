package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var embeddedStatic embed.FS

// staticFS 以根路径暴露 static/ 下的前端资源。
var staticFS fs.FS = func() fs.FS {
	sub, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		panic(err)
	}
	return sub
}()
