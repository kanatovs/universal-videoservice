package httpapi

import (
	"errors"
	"io/fs"
	"net/http"
)

// WithWebClient serves the built web client next to the API, from the same origin.
// Only the page and its assets are added; every other request goes to the API.
// mediaURL is the LiveKit WebSocket origin that browsers may connect to.
func WithWebClient(api http.Handler, files fs.FS, mediaURL string) (http.Handler, error) {
	if info, err := fs.Stat(files, "index.html"); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("web client directory must contain index.html")
	}
	connect := "'self'"
	if mediaURL != "" {
		// "ws" to "http" and "wss" to "https": the client explains failed connections over HTTP.
		connect += " " + mediaURL + " http" + mediaURL[len("ws"):]
	}
	// React and LiveKit components set inline styles. Scripts come only from this origin.
	policy := "default-src 'self'; connect-src " + connect +
		"; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:" +
		"; worker-src 'self' blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

	serve := func(w http.ResponseWriter, r *http.Request, name, cache string) {
		info, err := fs.Stat(files, name)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", cache)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.ServeFileFS(w, r, files, name)
	}
	mux := http.NewServeMux()
	mux.Handle("/", api)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		serve(w, r, "index.html", "no-cache")
	})
	// Vite puts a content hash in every asset name.
	mux.HandleFunc("GET /assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, "assets/"+r.PathValue("name"), "public, max-age=31536000, immutable")
	})
	return mux, nil
}
