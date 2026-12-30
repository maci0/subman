package window

import (
	"io/fs"
	"mime"
	"path"
	"strings"
)

// contentTypes names what Go's own table lacks. mime.TypeByExtension also
// reads the machine's tables, and the answer must not depend on them.
var contentTypes = map[string]string{
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".ttf":   "font/ttf",
	".txt":   "text/plain; charset=utf-8",
	".woff2": "font/woff2",
}

// pageFile returns the embedded file for a request path, its type, and the
// HTTP status.
func pageFile(assets fs.FS, urlPath string) (body []byte, contentType string, status int) {
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" {
		name = "index.html"
	}
	body, err := fs.ReadFile(assets, name)
	if err != nil {
		return nil, "text/plain; charset=utf-8", 404
	}
	ext := path.Ext(name)
	contentType = contentTypes[ext]
	if contentType == "" {
		contentType = mime.TypeByExtension(ext)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return body, contentType, 200
}
