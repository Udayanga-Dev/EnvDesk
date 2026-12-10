package workbench

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web/index.html web/styles.css web/app.js
var embedded embed.FS

func registerAssets(mux *http.ServeMux) {
	assets, err := fs.Sub(embedded, "web")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(assets)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		files.ServeHTTP(w, r)
	})
	mux.Handle("GET /{$}", handler)
	mux.Handle("GET /styles.css", handler)
	mux.Handle("GET /app.js", handler)
}
