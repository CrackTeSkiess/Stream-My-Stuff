package httpapi

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
)

func (a *API) artists(w http.ResponseWriter, r *http.Request, _ identity) error {
	page, err := pageParams(r)
	if err != nil {
		return err
	}
	list, err := a.Store.Artists(r.Context(), page)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (a *API) artist(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	artist, err := a.Store.Artist(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, artist)
}

func (a *API) albums(w http.ResponseWriter, r *http.Request, _ identity) error {
	page, err := pageParams(r)
	if err != nil {
		return err
	}
	artist, err := intParam(r, "artist", 0)
	if err != nil {
		return err
	}
	list, err := a.Store.Albums(r.Context(), int64(artist), page)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (a *API) album(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	album, tracks, err := a.Store.Album(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"album": album, "tracks": tracks})
}

func (a *API) tracks(w http.ResponseWriter, r *http.Request, _ identity) error {
	page, err := pageParams(r)
	if err != nil {
		return err
	}
	artist, err := intParam(r, "artist", 0)
	if err != nil {
		return err
	}
	list, err := a.Store.Tracks(r.Context(), int64(artist), page)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (a *API) track(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := a.Store.Track(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t)
}

func (a *API) search(w http.ResponseWriter, r *http.Request, _ identity) error {
	limit, err := intParam(r, "limit", 20)
	if err != nil {
		return err
	}
	res, err := a.Store.Search(r.Context(), r.URL.Query().Get("q"), min(limit, maxLimit))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, res)
}

// cover envoie la pochette réduite d'un album. Avec v=<version> à jour, le
// navigateur peut la garder indéfiniment.
func (a *API) cover(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	size, err := intParam(r, "size", media.CoverSizes[0])
	if err != nil {
		return err
	}
	if !slices.Contains(media.CoverSizes, size) {
		return badRequest(fmt.Sprintf("Taille inconnue, valeurs possibles : %v.", media.CoverSizes))
	}
	t, err := a.Store.CoverTrack(r.Context(), id)
	if err != nil {
		return err
	}
	source := t.Path
	if t.CoverSource != store.CoverEmbedded {
		source = store.FolderCoverPath(t.CoverSource)
	}
	f, err := a.Covers.Open(r.Context(), t.Cover, filepath.Join(a.LibraryRoot, source), size)
	if errors.Is(err, media.ErrBadImage) || errors.Is(err, fs.ErrNotExist) {
		slog.Warn("pochette illisible", "fichier", source, "erreur", err)
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("ETag", fmt.Sprintf(`"%s-%d"`, t.Cover, size))
	h.Set("Cache-Control", "private, no-cache")
	if r.URL.Query().Get("v") == t.Cover {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

// delivery est la façon dont un morceau sera envoyé pour une qualité donnée.
type delivery struct {
	track     store.Track
	source    media.Source
	quality   media.Quality
	transcode bool
}

func (a *API) delivery(r *http.Request) (delivery, error) {
	id, err := pathID(r)
	if err != nil {
		return delivery{}, err
	}
	q, err := media.ParseQuality(r.URL.Query().Get("quality"))
	if err != nil {
		return delivery{}, badRequest(err.Error())
	}
	t, err := a.Store.Track(r.Context(), id)
	if err != nil {
		return delivery{}, err
	}
	return delivery{
		track:     t,
		source:    media.Source{Path: filepath.Join(a.LibraryRoot, t.Path), Size: t.Size, MtimeNs: t.MtimeNs, Channels: t.Channels},
		quality:   q,
		transcode: q.NeedsTranscode(t.Bitrate),
	}, nil
}

// stream envoie un morceau. Les en-têtes X-Stream-* disent ce qui est vraiment
// envoyé. « Accept-Ranges: none » signale une conversion en cours : pour avancer,
// il faut refaire la demande avec start=<secondes>. Un fichier complet ignore
// start (X-Stream-Start vaut alors 0) et s'utilise avec Range.
func (a *API) stream(w http.ResponseWriter, r *http.Request, _ identity) error {
	d, err := a.delivery(r)
	if err != nil {
		return err
	}
	var start time.Duration
	if s := r.URL.Query().Get("start"); s != "" {
		seconds, err := strconv.ParseFloat(s, 64)
		if err != nil || !(seconds >= 0 && seconds*1000 < float64(d.track.DurationMs)) {
			return badRequest("Position de départ invalide.")
		}
		start = time.Duration(seconds*1000) * time.Millisecond
	}

	h := w.Header()
	h.Set("Cache-Control", "private, no-cache")
	if !d.transcode {
		f, err := os.Open(d.source.Path)
		if errors.Is(err, fs.ErrNotExist) {
			return apiError{http.StatusNotFound, "file_missing", "Le fichier n'est plus sur le disque."}
		}
		if err != nil {
			return err
		}
		defer f.Close()
		contentType := map[string]string{"flac": "audio/flac", "mp3": "audio/mpeg"}[d.track.Codec]
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		d.describe(h, contentType, d.track.Codec, d.track.Bitrate, 0)
		return d.serveFile(w, r, f)
	}

	if r.Method == http.MethodHead && !a.Transcoder.Cached(d.source, d.quality) {
		d.describe(h, "audio/ogg", "opus", int(d.quality)*1000, start)
		h.Set("Accept-Ranges", "none")
		return nil
	}
	f, live, err := a.Transcoder.Open(d.source, d.quality, start)
	if err != nil {
		return err
	}
	if f != nil {
		defer f.Close()
		d.describe(h, "audio/ogg", "opus", int(d.quality)*1000, 0)
		return d.serveFile(w, r, f)
	}
	defer live.Close()
	if err := live.Wait(r.Context()); err != nil {
		return err
	}
	d.describe(h, "audio/ogg", "opus", int(d.quality)*1000, start)
	h.Set("Accept-Ranges", "none")
	flusher := http.NewResponseController(w)
	if err := live.Copy(r.Context(), w, func() { flusher.Flush() }); err != nil {
		if r.Context().Err() == nil {
			slog.Warn("flux interrompu", "morceau", d.track.ID, "erreur", err)
		}
		// Coupe la connexion : le client ne doit pas croire le morceau complet.
		panic(http.ErrAbortHandler)
	}
	return nil
}

func (d delivery) describe(h http.Header, contentType, format string, bitrate int, start time.Duration) {
	h.Set("Content-Type", contentType)
	h.Set("X-Stream-Format", format)
	h.Set("X-Stream-Bitrate", strconv.Itoa(bitrate))
	h.Set("X-Stream-Start", strconv.FormatFloat(start.Seconds(), 'f', -1, 64))
}

func (d delivery) serveFile(w http.ResponseWriter, r *http.Request, f *os.File) error {
	// L'ETag dépend de la source et non du fichier de cache, dont la date change
	// à chaque écoute : sinon les demandes Range successives échoueraient.
	variant := "original"
	if d.transcode {
		variant = d.quality.String()
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%x-%x-%s"`, d.track.ID, d.source.Size, d.source.MtimeNs, variant))
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

// prepare convertit à l'avance un morceau qui va bientôt être écouté.
func (a *API) prepare(w http.ResponseWriter, r *http.Request, _ identity) error {
	d, err := a.delivery(r)
	if err != nil {
		return err
	}
	if d.transcode {
		if err := a.Transcoder.Prepare(d.source, d.quality); err != nil {
			return err
		}
	}
	ready := !d.transcode || a.Transcoder.Cached(d.source, d.quality)
	return writeJSON(w, http.StatusAccepted, map[string]bool{"ready": ready})
}
