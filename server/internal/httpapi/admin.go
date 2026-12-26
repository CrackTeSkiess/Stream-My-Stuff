package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/library"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
)

func (a *API) scanStatus(w http.ResponseWriter, r *http.Request, _ identity) error {
	return writeJSON(w, http.StatusOK, a.Scanner.Status())
}

func (a *API) startScan(w http.ResponseWriter, r *http.Request, _ identity) error {
	scan, err := a.Scanner.Begin()
	if err != nil {
		return err
	}
	go scan(a.Background)
	return writeJSON(w, http.StatusAccepted, a.Scanner.Status())
}

func (a *API) status(w http.ResponseWriter, r *http.Request, _ identity) error {
	disk, err := library.DiskUsage(a.LibraryRoot)
	if err != nil {
		return err
	}
	counts, err := a.Store.Counts(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{
		"disk":    disk,
		"library": counts,
		"cache":   map[string]int64{"size": a.Transcoder.Size(), "max": a.Transcoder.MaxSize()},
		"scan":    a.Scanner.Status(),
	})
}

// ---- Morceaux ----

func (a *API) editTrack(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var patch library.TagPatch
	if err := readJSON(w, r, &patch); err != nil {
		return err
	}
	t, err := a.Manager.EditTags(r.Context(), id, patch)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t)
}

func (a *API) setCover(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	image, err := io.ReadAll(http.MaxBytesReader(w, r.Body, media.MaxImage))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return apiError{http.StatusRequestEntityTooLarge, "too_large", "Cette image est trop grosse (20 Mo au plus)."}
	}
	if err != nil {
		return err
	}
	t, err := a.Manager.SetCover(r.Context(), id, image)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t)
}

func (a *API) trashTrack(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := a.Manager.Trash(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- Envoi ----

func (a *API) uploads(w http.ResponseWriter, r *http.Request, _ identity) error {
	list, err := a.Manager.Pending(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

// upload reçoit un fichier, qui forme tout le corps de la requête.
func (a *API) upload(w http.ResponseWriter, r *http.Request, _ identity) error {
	p, err := a.Manager.Receive(r.Context(), r.URL.Query().Get("name"), r.ContentLength, r.Body)
	if err != nil {
		// Les navigateurs ne lisent la réponse qu'après avoir tout envoyé.
		io.Copy(io.Discard, io.LimitReader(r.Body, library.MaxUpload))
		return err
	}
	return writeJSON(w, http.StatusCreated, p)
}

func (a *API) importUpload(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Tags    library.TagPatch
		Replace int64
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	t, err := a.Manager.Import(r.Context(), id, in.Tags, in.Replace)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t)
}

func (a *API) discardUpload(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := a.Manager.Discard(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- Corbeille ----

func (a *API) trash(w http.ResponseWriter, r *http.Request, _ identity) error {
	list, err := a.Manager.TrashList()
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (a *API) emptyTrash(w http.ResponseWriter, r *http.Request, _ identity) error {
	if err := a.Manager.EmptyTrash(); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) restore(w http.ResponseWriter, r *http.Request, _ identity) error {
	t, err := a.Manager.Restore(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t)
}
