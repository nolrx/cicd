package api

import (
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/webembed"
)

// mountSPA serves the embedded single-page app in prod builds, falling back to
// index.html for client-side routes. In dev builds there is no embedded SPA, so
// this is a no-op and Vite serves the frontend.
func (s *Server) mountSPA(r chi.Router) {
	fsys, ok := webembed.FS()
	if !ok {
		return
	}
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api") || strings.HasPrefix(req.URL.Path, "/ws") {
			writeError(w, http.StatusNotFound, "not_found", "未找到")
			return
		}
		p := strings.TrimPrefix(req.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(fsys, p); err != nil {
			p = "index.html" // SPA fallback
		}
		f, err := fsys.Open(p)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		defer f.Close()
		if rs, ok := f.(io.ReadSeeker); ok {
			http.ServeContent(w, req, p, time.Time{}, rs)
			return
		}
		_, _ = io.Copy(w, f)
	})
}
