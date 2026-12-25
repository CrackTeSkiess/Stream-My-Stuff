// Package webui sert l'interface web, intégrée à l'exécutable.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// dist est rempli par « npm run build » dans web/. Sans cela, il ne contient
// que LISEZMOI.txt et le serveur fonctionne sans interface.
//
//go:embed dist
var dist embed.FS

func Handler() http.Handler {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return handler(files)
}

func handler(files fs.FS) http.Handler {
	_, err := fs.Stat(files, "index.html")
	built := err == nil
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !built {
			http.Error(w, "Ce programme a été compilé sans l'interface web. Voir server/README.md.", http.StatusNotFound)
			return
		}
		h := w.Header()
		// Tout vient du serveur : rien d'extérieur ne peut être chargé ou exécuté.
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			if _, err := fs.Stat(files, r.URL.Path[1:]); err == nil {
				// Le nom de ces fichiers change avec leur contenu.
				h.Set("Cache-Control", "public, max-age=31536000, immutable")
			}
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		server.ServeHTTP(w, r)
	})
}
