package web

import (
	"embed"
	"net/http"
)

//go:embed static/htmx.min.js
var staticFiles embed.FS

func (a *App) handleHTMX(w http.ResponseWriter, r *http.Request) {
	data, err := staticFiles.ReadFile("static/htmx.min.js")
	if err != nil {
		a.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
