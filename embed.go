package starmedge

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:web/dist
var webDist embed.FS

// GetFrontendFS returns the embedded production frontend rooted at web/dist.
func GetFrontendFS() http.FileSystem {
	sub, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		panic(err)
	}
	return http.FS(sub)
}
