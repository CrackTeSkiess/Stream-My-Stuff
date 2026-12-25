package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/auth"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
)

func (a *API) login(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Name, Password, Device string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u, hash, err := a.Store.Credentials(r.Context(), in.Name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	ok, err := auth.CheckPassword(r.Context(), hash, in.Password)
	if err != nil {
		return err
	}
	if !ok {
		return apiError{http.StatusUnauthorized, "bad_credentials", "Nom ou mot de passe incorrect."}
	}
	device := strings.TrimSpace(in.Device)
	if device == "" {
		device = "Appareil sans nom"
	}
	if utf8.RuneCountInString(device) > 100 {
		return badRequest("Nom d'appareil trop long.")
	}
	token, tokenHash := auth.NewToken()
	if err := a.Store.CreateSession(r.Context(), u.ID, tokenHash, device); err != nil {
		return err
	}
	http.SetCookie(w, newCookie(r, token, int(SessionIdle.Seconds())))
	return writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func newCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/api/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		// Derrière un proxy HTTPS (tailscale serve), r.TLS est vide.
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
}

func (a *API) logout(w http.ResponseWriter, r *http.Request, who identity) error {
	if err := a.Store.DeleteSession(r.Context(), who.user.ID, who.session); err != nil {
		return err
	}
	http.SetCookie(w, newCookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) me(w http.ResponseWriter, r *http.Request, who identity) error {
	return writeJSON(w, http.StatusOK, who.user)
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request, who identity) error {
	var in struct{ Current, New string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	_, hash, err := a.Store.Credentials(r.Context(), who.user.Name)
	if err != nil {
		return err
	}
	ok, err := auth.CheckPassword(r.Context(), hash, in.Current)
	if err != nil {
		return err
	}
	if !ok {
		return apiError{http.StatusForbidden, "bad_credentials", "Mot de passe actuel incorrect."}
	}
	return a.setPassword(w, r, who.user.ID, in.New, who.session)
}

func (a *API) setPassword(w http.ResponseWriter, r *http.Request, userID int64, password string, keepSession int64) error {
	hash, err := auth.HashPassword(r.Context(), password)
	if err != nil {
		return err
	}
	if err := a.Store.SetPassword(r.Context(), userID, hash, keepSession); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) sessions(w http.ResponseWriter, r *http.Request, who identity) error {
	list, err := a.Store.Sessions(r.Context(), who.user.ID)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Current = list[i].ID == who.session
	}
	return writeJSON(w, http.StatusOK, list)
}

func (a *API) deleteSession(w http.ResponseWriter, r *http.Request, who identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := a.Store.DeleteSession(r.Context(), who.user.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- Administration ----

func (a *API) users(w http.ResponseWriter, r *http.Request, _ identity) error {
	list, err := a.Store.Users(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request, _ identity) error {
	var in struct {
		Name, Password string
		IsAdmin        bool
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 50 {
		return badRequest("Le nom doit faire entre 1 et 50 caractères.")
	}
	hash, err := auth.HashPassword(r.Context(), in.Password)
	if err != nil {
		return err
	}
	u, err := a.Store.CreateUser(r.Context(), name, hash, in.IsAdmin)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, u)
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request, who identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Password string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return a.setPassword(w, r, id, in.Password, who.session)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request, _ identity) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := a.Store.DeleteUser(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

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
