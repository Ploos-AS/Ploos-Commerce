package merchant

import (
	"io"
	"net/http"
	"strconv"
)

func (s Service) Handler(fallback http.Handler) http.Handler {
	if s.Config == nil {
		return fallback
	}
	published := make(map[string]Definition)
	for _, d := range s.Config.feeds {
		if d.Enabled && d.Public && len(d.slugs) > 0 {
			published[d.Path] = d
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, ok := published[r.URL.Path]
		if !ok {
			fallback.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		file, header, size, err := s.currentSnapshot(d)
		if err != nil {
			w.Header().Set("Retry-After", "300")
			http.Error(w, "Feed temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		defer file.Close()
		w.Header().Set("Content-Type", formats[d.Platform].mime)
		w.Header().Set("ETag", `"`+header.ETag+`"`)
		w.Header().Set("X-Feed-Product-Count", strconv.Itoa(header.Products))
		http.ServeContent(w, r, d.Name+"."+d.Extension, header.GeneratedAt,
			io.NewSectionReader(file, snapshotHeader, size))
	})
}
