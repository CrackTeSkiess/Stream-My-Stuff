package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/auth"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/library"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/testaudio"
)

type env struct {
	t    *testing.T
	url  string
	root string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	tr, err := media.NewTranscoder(media.Config{Dir: t.TempDir(), MaxBytes: 1e9, Parallel: 2, Complexity: 5})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tr.Close)
	for name, admin := range map[string]bool{"admin": true, "zoe": false} {
		hash, err := auth.HashPassword(t.Context(), "motdepasse")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateUser(t.Context(), name, hash, admin); err != nil {
			t.Fatal(err)
		}
	}
	covers, err := media.NewCovers(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager, err := library.NewManager(t.Context(), root, st)
	if err != nil {
		t.Fatal(err)
	}
	api := &API{
		Store: st, Scanner: library.NewScanner(root, st), Manager: manager, Transcoder: tr, Covers: covers,
		LibraryRoot: root, Background: t.Context(),
	}
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(srv.Close)
	return &env{t, srv.URL + "/api/v1", root}
}

// do envoie une requête et vérifie le code de réponse.
func (e *env) do(method, path, token, body string, want int, headers ...string) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	if res.StatusCode != want {
		e.t.Fatalf("%s %s : %d au lieu de %d\n%.300s", method, path, res.StatusCode, want, data)
	}
	return res, data
}

func (e *env) login(name, password string) string {
	e.t.Helper()
	_, data := e.do("POST", "/auth/login", "", fmt.Sprintf(`{"name":%q,"password":%q}`, name, password), 200)
	var out struct{ Token string }
	json.Unmarshal(data, &out)
	return out.Token
}

func TestAccounts(t *testing.T) {
	e := newEnv(t)
	e.do("GET", "/tracks", "", "", 401)
	e.do("GET", "/tracks", "faux", "", 401)
	e.do("POST", "/auth/login", "", `{"name":"zoe","password":"mauvais mdp"}`, 401)
	e.do("POST", "/auth/login", "", `{"name":"inconnu","password":"motdepasse"}`, 401)
	e.do("POST", "/auth/login", "", `{`, 400)

	zoe, admin := e.login("zoe", "motdepasse"), e.login("admin", "motdepasse")
	e.do("GET", "/tracks", zoe, "", 200)
	e.do("GET", "/rien", zoe, "", 404)
	for _, path := range []string{"/admin/users", "/admin/scan", "/admin/status", "/admin/uploads", "/admin/trash"} {
		e.do("GET", path, zoe, "", 403)
		e.do("GET", path, admin, "", 200)
	}
	e.do("POST", "/admin/users", admin, `{"name":"léo","password":"court"}`, 400)
	e.do("POST", "/admin/users", admin, `{"name":" ","password":"motdepasse"}`, 400)
	_, data := e.do("POST", "/admin/users", admin, `{"name":"léo","password":"motdepasse"}`, 201)
	var leo store.User
	json.Unmarshal(data, &leo)
	e.do("POST", "/admin/users", admin, `{"name":"LÉO","password":"motdepasse"}`, 409)
	token := e.login("léo", "motdepasse")
	e.do("DELETE", "/admin/users/"+strconv.FormatInt(leo.ID, 10), admin, "", 204)
	e.do("GET", "/me", token, "", 401)

	other := e.login("zoe", "motdepasse")
	e.do("PUT", "/me/password", zoe, `{"current":"faux","new":"nouveaumdp"}`, 403)
	e.do("PUT", "/me/password", zoe, `{"current":"motdepasse","new":"nouveaumdp"}`, 204)
	e.do("GET", "/me", zoe, "", 200)
	e.do("GET", "/me", other, "", 401)
	e.login("zoe", "nouveaumdp")
	e.do("POST", "/auth/logout", zoe, "", 204)
	e.do("GET", "/me", zoe, "", 401)
}

func TestCookie(t *testing.T) {
	e := newEnv(t)
	res, _ := e.do("POST", "/auth/login", "", `{"name":"zoe","password":"motdepasse"}`, 200, "X-Forwarded-Proto", "https")
	c := res.Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie : %v", c)
	}
	cookie := c.Name + "=" + c.Value
	e.do("GET", "/me", "", "", 200, "Cookie", cookie)
	e.do("POST", "/auth/logout", "", "", 403, "Cookie", cookie, "Sec-Fetch-Site", "cross-site")
	e.do("POST", "/auth/logout", "", "", 204, "Cookie", cookie, "Sec-Fetch-Site", "same-origin")
}

func TestUploadToTrash(t *testing.T) {
	e := newEnv(t)
	admin, zoe := e.login("admin", "motdepasse"), e.login("zoe", "motdepasse")
	src := filepath.Join(t.TempDir(), "a.flac")
	testaudio.Make(t, src, 1, map[string]string{"title": "Un"})
	audio, _ := os.ReadFile(src)
	e.do("POST", "/admin/uploads?name=a.flac", zoe, string(audio), 403)
	e.do("POST", "/admin/uploads?name=a.txt", admin, "x", 415)
	e.do("POST", "/admin/uploads?name=a.mp3", admin, "x", 422)
	_, data := e.do("POST", "/admin/uploads?name=a.flac", admin, string(audio), 201)
	var pending library.Pending
	json.Unmarshal(data, &pending)
	e.do("POST", "/admin/uploads?name=b.flac", admin, string(audio), 409)

	path := fmt.Sprintf("/admin/uploads/%d", pending.ID)
	_, data = e.do("POST", path+"/import", admin, `{"tags":{"title":""}}`, 400)
	if !strings.Contains(string(data), "Le titre ne peut pas être vide.") {
		t.Errorf("message : %s", data)
	}
	_, data = e.do("POST", path+"/import", admin, `{"tags":{"title":"Deux","trackNo":3}}`, 200)
	var tr store.Track
	json.Unmarshal(data, &tr)
	if tr.Title != "Deux" || tr.TrackNo != 3 {
		t.Errorf("ajouté : %s", data)
	}
	e.do("POST", path+"/import", admin, `{}`, 404)

	track, cover := fmt.Sprintf("/admin/tracks/%d", tr.ID), fmt.Sprintf("/albums/%d/cover", tr.AlbumID)
	e.do("GET", cover, zoe, "", 404)
	e.do("PATCH", track, zoe, `{"title":"x"}`, 403)
	e.do("PATCH", track, admin, `{"title":"Trois"}`, 200)
	e.do("PUT", track+"/cover", admin, "pas une image", 422)
	png := filepath.Join(t.TempDir(), "a.png")
	testaudio.Picture(t, png, "400x400")
	image, _ := os.ReadFile(png)
	_, data = e.do("PUT", track+"/cover", admin, string(image), 200)
	json.Unmarshal(data, &tr)
	e.do("GET", cover, "", "", 401)
	e.do("GET", cover+"?size=5000", zoe, "", 400)
	res, _ := e.do("GET", cover+"?size=300&v="+tr.Cover, zoe, "", 200)
	if res.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("pochette : %v", res.Header)
	}
	if res, _ := e.do("GET", cover+"?v=vieux", zoe, "", 200); strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Error("une vieille adresse est gardée en cache")
	}

	e.do("DELETE", track, zoe, "", 403)
	e.do("DELETE", track, admin, "", 204)
	e.do("GET", fmt.Sprintf("/tracks/%d", tr.ID), zoe, "", 404)
	var trash []library.Trashed
	_, data = e.do("GET", "/admin/trash", admin, "", 200)
	json.Unmarshal(data, &trash)
	e.do("POST", "/admin/trash/"+trash[0].ID+"/restore", admin, "", 200)
	e.do("DELETE", "/admin/trash", admin, "", 204)
	_, data = e.do("GET", "/admin/status", admin, "", 200)
	if !strings.Contains(string(data), `"tracks":1`) {
		t.Errorf("état : %s", data)
	}
}

func seconds(t *testing.T, audio []byte) float64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "recu")
	os.WriteFile(path, audio, 0o644)
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatalf("audio reçu illisible : %v", err)
	}
	s, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return s
}

func TestStream(t *testing.T) {
	e := newEnv(t)
	flac, mp3 := filepath.Join(e.root, "a.flac"), filepath.Join(e.root, "b.mp3")
	testaudio.Make(t, flac, 60, map[string]string{"title": "A"})
	testaudio.Make(t, mp3, 5, map[string]string{"title": "B"}, "-b:a", "128k")
	admin := e.login("admin", "motdepasse")
	e.do("POST", "/admin/scan", admin, "", 202)
	var status library.Status
	for range 400 {
		_, data := e.do("GET", "/admin/scan", admin, "", 200)
		json.Unmarshal(data, &status)
		if !status.Running {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if status.Saved != 2 {
		t.Fatalf("analyse : %+v", status)
	}
	token := e.login("zoe", "motdepasse")
	_, data := e.do("GET", "/tracks", token, "", 200)
	if bytes.Contains(data, []byte("a.flac")) {
		t.Error("l'API montre les chemins du serveur")
	}
	var tracks []store.Track
	json.Unmarshal(data, &tracks)
	a, b := fmt.Sprintf("/tracks/%d/", tracks[0].ID), fmt.Sprintf("/tracks/%d/", tracks[1].ID)
	_, data = e.do("GET", fmt.Sprintf("/artists/%d", tracks[0].ArtistID), token, "", 200)
	if !strings.Contains(string(data), "Artiste inconnu") {
		t.Errorf("artiste : %s", data)
	}
	e.do("GET", "/artists/999", token, "", 404)
	expect := func(res *http.Response, headers ...string) {
		t.Helper()
		for i := 0; i < len(headers); i += 2 {
			if got := res.Header.Get(headers[i]); got != headers[i+1] {
				t.Errorf("%s : %q au lieu de %q", headers[i], got, headers[i+1])
			}
		}
	}

	original, _ := os.ReadFile(flac)
	res, body := e.do("GET", a+"stream", token, "", 200)
	expect(res, "Content-Type", "audio/flac", "X-Stream-Format", "flac", "Accept-Ranges", "bytes")
	if !bytes.Equal(body, original) {
		t.Error("l'original est modifié")
	}
	res, body = e.do("GET", a+"stream", token, "", 206, "Range", "bytes=100-199")
	if !bytes.Equal(body, original[100:200]) {
		t.Error("mauvaise plage")
	}
	light, _ := os.ReadFile(mp3)
	res, body = e.do("GET", b+"stream?quality=192", token, "", 200)
	expect(res, "Content-Type", "audio/mpeg", "X-Stream-Format", "mp3", "X-Stream-Bitrate", "128000")
	if !bytes.Equal(body, light) {
		t.Error("un MP3 déjà léger a été converti")
	}

	// Pas encore convertie : interroger ne lance rien, start donne un flux partiel.
	res, _ = e.do("HEAD", a+"stream?quality=128", token, "", 200)
	expect(res, "Accept-Ranges", "none", "X-Stream-Format", "opus")
	res, body = e.do("GET", a+"stream?quality=128&start=45.5", token, "", 200)
	expect(res, "Accept-Ranges", "none", "X-Stream-Start", "45.5")
	if s := seconds(t, body); s < 14 || s > 15 {
		t.Errorf("flux partiel de %v s", s)
	}
	res, full := e.do("GET", a+"stream?quality=128", token, "", 200)
	expect(res, "Accept-Ranges", "none", "Content-Type", "audio/ogg", "X-Stream-Bitrate", "128000")
	if s := seconds(t, full); s < 59.9 || s > 60.1 {
		t.Errorf("conversion de %v s", s)
	}
	if kbps := len(full) * 8 / 60 / 1000; kbps < 90 || kbps > 150 {
		t.Errorf("débit obtenu : %d kb/s", kbps)
	}

	// Convertie : c'est un fichier ordinaire, start est ignoré.
	for range 200 {
		if res, _ = e.do("HEAD", a+"stream?quality=128", token, "", 200); res.Header.Get("Accept-Ranges") == "bytes" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	etag := res.Header.Get("ETag")
	res, body = e.do("GET", a+"stream?quality=128&start=45", token, "", 206, "Range", "bytes=5000-5999", "If-Range", etag)
	expect(res, "X-Stream-Start", "0", "ETag", etag)
	if !bytes.Equal(body, full[5000:6000]) {
		t.Error("le cache diffère du flux envoyé pendant la conversion")
	}
	_, data = e.do("POST", a+"prepare?quality=128", token, "", 202)
	if !strings.Contains(string(data), "true") {
		t.Errorf("prepare : %s", data)
	}

	for _, q := range []string{"quality=12", "start=-1", "start=60", "start=NaN", "start=x"} {
		e.do("GET", a+"stream?"+q, token, "", 400)
	}
	e.do("GET", "/tracks/999/stream", token, "", 404)
	e.do("GET", a+"stream", "", "", 401)
	os.Remove(mp3)
	e.do("GET", b+"stream", token, "", 404)
}
