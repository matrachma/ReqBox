package server

import (
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const notBuiltPage = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">
<title>ReqBox</title></head><body style="font-family:monospace;background:#0b0e14;color:#e6e6e6;padding:24px">
<h1>ReqBox</h1><p>The API is running, but the frontend was not embedded in this binary.</p>
<p>Build it with <code>./build.sh</code> (or <code>make</code>) and restart.</p></body></html>`

// staticHandler serves the embedded SPA. Unknown non-file paths fall back to
// index.html so client-side routes work; hashed assets get long cache headers.
func staticHandler(assets fs.FS, built bool) http.Handler {
	fileServer := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !built {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, notBuiltPage)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if st, err := fs.Stat(assets, p); err != nil || st.IsDir() {
			// SPA fallback for anything that doesn't look like a file.
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			p = "index.html"
		}

		switch {
		case strings.HasPrefix(p, "assets/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case p == "sw.js":
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Service-Worker-Allowed", "/")
		case p == "index.html":
			w.Header().Set("Cache-Control", "no-cache")
		default:
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		if p == "manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}

		if p == "index.html" {
			f, err := assets.Open("index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, "index.html", time.Time{}, f.(io.ReadSeeker))
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + p
		fileServer.ServeHTTP(w, r2)
	})
}
