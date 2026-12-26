// Package httpapi expose l'API utilisée par le web et l'application Android.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/auth"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/library"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/tags"
)

const (
	// SessionIdle est la durée d'inutilisation après laquelle une session expire.
	SessionIdle   = 90 * 24 * time.Hour
	sessionCookie = "session"
	maxBody       = 1 << 20
	defaultLimit  = 100
	maxLimit      = 500
)

type API struct {
	Store       *store.Store
	Scanner     *library.Scanner
	Manager     *library.Manager
	Transcoder  *media.Transcoder
	Covers      *media.Covers
	LibraryRoot string
	// Background sert aux analyses, qui continuent après la requête.
	Background context.Context
}

// identity est l'auteur de la requête.
type identity struct {
	user    store.User
	session int64
}

// handler traite une requête authentifiée. Une erreur renvoyée devient la réponse.
type handler func(w http.ResponseWriter, r *http.Request, who identity) error

// apiError est une erreur dont le message peut être montré à l'utilisateur.
type apiError struct {
	status  int
	code    string
	message string
}

func (e apiError) Error() string { return e.message }

func badRequest(message string) error {
	return apiError{http.StatusBadRequest, "bad_request", message}
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	user := func(pattern string, h handler) { mux.HandleFunc(pattern, a.authenticated(h, false)) }
	admin := func(pattern string, h handler) { mux.HandleFunc(pattern, a.authenticated(h, true)) }

	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if err := a.login(w, r); err != nil {
			writeError(w, r, err)
		}
	})
	user("POST /api/v1/auth/logout", a.logout)
	user("GET /api/v1/me", a.me)
	user("PUT /api/v1/me/password", a.changePassword)
	user("GET /api/v1/me/sessions", a.sessions)
	user("DELETE /api/v1/me/sessions/{id}", a.deleteSession)

	user("GET /api/v1/artists", a.artists)
	user("GET /api/v1/artists/{id}", a.artist)
	user("GET /api/v1/albums", a.albums)
	user("GET /api/v1/albums/{id}", a.album)
	user("GET /api/v1/albums/{id}/cover", a.cover)
	user("GET /api/v1/tracks", a.tracks)
	user("GET /api/v1/tracks/{id}", a.track)
	user("GET /api/v1/search", a.search)
	user("GET /api/v1/tracks/{id}/stream", a.stream)
	user("POST /api/v1/tracks/{id}/prepare", a.prepare)

	admin("GET /api/v1/admin/users", a.users)
	admin("POST /api/v1/admin/users", a.createUser)
	admin("PUT /api/v1/admin/users/{id}/password", a.resetPassword)
	admin("DELETE /api/v1/admin/users/{id}", a.deleteUser)
	admin("GET /api/v1/admin/scan", a.scanStatus)
	admin("POST /api/v1/admin/scan", a.startScan)
	admin("GET /api/v1/admin/status", a.status)
	admin("PATCH /api/v1/admin/tracks/{id}", a.editTrack)
	admin("PUT /api/v1/admin/tracks/{id}/cover", a.setCover)
	admin("DELETE /api/v1/admin/tracks/{id}", a.trashTrack)
	admin("GET /api/v1/admin/uploads", a.uploads)
	admin("POST /api/v1/admin/uploads", a.upload)
	admin("POST /api/v1/admin/uploads/{id}/import", a.importUpload)
	admin("DELETE /api/v1/admin/uploads/{id}", a.discardUpload)
	admin("GET /api/v1/admin/trash", a.trash)
	admin("DELETE /api/v1/admin/trash", a.emptyTrash)
	admin("POST /api/v1/admin/trash/{id}/restore", a.restore)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeError(w, r, store.ErrNotFound) })

	// Refuse les écritures déclenchées depuis un autre site avec le cookie.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (a *API) authenticated(h handler, adminOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who, err := a.identify(r)
		if err == nil && adminOnly && !who.user.IsAdmin {
			err = apiError{http.StatusForbidden, "forbidden", "Réservé aux administrateurs."}
		}
		if err == nil {
			err = h(w, r, who)
		}
		if err != nil {
			writeError(w, r, err)
		}
	}
}

// identify lit le jeton dans l'en-tête Authorization (application) ou dans le
// cookie (navigateur, dont la balise audio ne peut pas envoyer d'en-tête).
func (a *API) identify(r *http.Request) (identity, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		if c, err := r.Cookie(sessionCookie); err == nil {
			token = c.Value
		}
	}
	denied := apiError{http.StatusUnauthorized, "unauthorized", "Connexion requise."}
	if token == "" {
		return identity{}, denied
	}
	u, session, err := a.Store.UseSession(r.Context(), auth.HashToken(token), SessionIdle)
	if errors.Is(err, store.ErrNotFound) {
		return identity{}, denied
	}
	return identity{u, session}, err
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // un échec ici signifie que le client est parti
	return nil
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // le client est parti
	}
	var e apiError
	var invalid library.InvalidTags
	switch {
	case errors.As(err, &e):
	case errors.Is(err, store.ErrNotFound):
		e = apiError{http.StatusNotFound, "not_found", "Introuvable."}
	case errors.Is(err, store.ErrConflict):
		e = apiError{http.StatusConflict, "conflict", "Ce nom est déjà pris."}
	case errors.Is(err, store.ErrLastAdmin):
		e = apiError{http.StatusConflict, "last_admin", "Il doit rester au moins un administrateur."}
	case errors.Is(err, auth.ErrPasswordLength):
		e = apiError{http.StatusBadRequest, "bad_password", err.Error()}
	case errors.Is(err, library.ErrRunning):
		e = apiError{http.StatusConflict, "scan_running", "Une analyse est déjà en cours."}
	case errors.Is(err, media.ErrBusy):
		e = apiError{http.StatusTooManyRequests, "busy", "Trop de conversions en attente."}
	case errors.As(err, &invalid):
		e = apiError{http.StatusBadRequest, "invalid_tags", err.Error()}
	case errors.Is(err, library.ErrUnsupported):
		e = apiError{http.StatusUnsupportedMediaType, "unsupported", sentence(err)}
	case errors.Is(err, library.ErrTooLarge):
		e = apiError{http.StatusRequestEntityTooLarge, "too_large", sentence(err)}
	case errors.Is(err, library.ErrWaiting):
		e = apiError{http.StatusConflict, "waiting", sentence(err)}
	case errors.Is(err, library.ErrDiskFull), errors.Is(err, syscall.ENOSPC):
		e = apiError{http.StatusInsufficientStorage, "disk_full", sentence(library.ErrDiskFull)}
	case errors.Is(err, library.ErrUnplugged):
		e = apiError{http.StatusServiceUnavailable, "unplugged", sentence(err)}
	case errors.Is(err, library.ErrUnreadable), errors.Is(err, library.ErrMismatch), errors.Is(err, tags.ErrDamaged):
		e = apiError{http.StatusUnprocessableEntity, "unreadable", sentence(err)}
	case errors.Is(err, media.ErrBadImage):
		e = apiError{http.StatusUnprocessableEntity, "bad_image", sentence(media.ErrBadImage)}
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		slog.Error("accès refusé", "chemin", r.URL.Path, "erreur", err)
		e = apiError{http.StatusInternalServerError, "read_only", "Le serveur n'a pas le droit de modifier le dossier de musique."}
	default:
		slog.Error("requête en échec", "méthode", r.Method, "chemin", r.URL.Path, "erreur", err)
		e = apiError{http.StatusInternalServerError, "internal", "Erreur interne du serveur."}
	}
	writeJSON(w, e.status, map[string]any{"error": map[string]string{"code": e.code, "message": e.message}})
}

// sentence met une erreur en forme pour l'affichage.
func sentence(err error) string {
	first, size := utf8.DecodeRuneInString(err.Error())
	return string(unicode.ToUpper(first)) + err.Error()[size:] + "."
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		return badRequest("Contenu JSON invalide.")
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// intParam lit un entier positif de l'URL, ou renvoie fallback s'il est absent.
func intParam(r *http.Request, name string, fallback int) (int, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, badRequest("Paramètre « " + name + " » invalide.")
	}
	return n, nil
}

func pageParams(r *http.Request) (store.Page, error) {
	limit, err := intParam(r, "limit", defaultLimit)
	if err != nil {
		return store.Page{}, err
	}
	offset, err := intParam(r, "offset", 0)
	return store.Page{Limit: min(limit, maxLimit), Offset: offset}, err
}
