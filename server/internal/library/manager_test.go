package library

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/testaudio"
)

type fixture struct {
	*testing.T
	root string
	st   *store.Store
	m    *Manager
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m, err := NewManager(t.Context(), root, st)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t, root, st, m}
}

func (f *fixture) scan() {
	f.Helper()
	run, err := NewScanner(f.root, f.st).Begin()
	if err != nil {
		f.Fatal(err)
	}
	if err := run(f.Context()); err != nil {
		f.Fatal(err)
	}
}

func (f *fixture) tracks() []store.Track {
	f.Helper()
	list, err := f.st.Tracks(f.Context(), 0, store.Page{Limit: 50})
	if err != nil {
		f.Fatal(err)
	}
	return list
}

func (f *fixture) send(path, name string) (Pending, error) {
	f.Helper()
	file, err := os.Open(path)
	if err != nil {
		f.Fatal(err)
	}
	defer file.Close()
	return f.m.Receive(f.Context(), name, -1, file)
}

func (f *fixture) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(f.root, rel))
	return err == nil
}

func ptr[T any](v T) *T { return &v }

func TestImport(t *testing.T) {
	f := newFixture(t)
	src := filepath.Join(t.TempDir(), "s.flac")
	testaudio.Make(t, src, 2, map[string]string{"title": "AC/DC: live?", "artist": "Zoé", "album": "..", "track": "2", "disc": "1"})
	p, err := f.send(src, "../../évasion.flac")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "évasion.flac" || p.Track.Artist != "Zoé" || len(p.Duplicates) != 0 {
		t.Errorf("reçu : %+v", p)
	}
	if _, err := f.send(src, "encore.flac"); err != ErrWaiting {
		t.Errorf("envoyé deux fois : %v", err)
	}
	f.scan()
	if n := len(f.tracks()); n != 0 {
		t.Errorf("l'analyse voit les fichiers en attente : %d", n)
	}
	for _, bad := range []TagPatch{{Title: ptr(" ")}, {Artist: ptr("a\nb")}, {Year: ptr(-1)}} {
		var invalid InvalidTags
		if _, err := f.m.Import(t.Context(), p.ID, bad, 0); !errors.As(err, &invalid) {
			t.Errorf("tags invalides : %v", err)
		}
	}
	got, err := f.m.Import(t.Context(), p.ID, TagPatch{Artist: ptr("Zoé & Léo"), Year: ptr(1999)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Artist != "Zoé & Léo" || got.AlbumArtist != "Zoé" || got.Year != 1999 {
		t.Errorf("ajouté : %+v", got)
	}
	if got.Path != filepath.Join("Zoé", "Sans nom", "1-02 - AC_DC_ live_.flac") || !f.exists(got.Path) {
		t.Errorf("rangé dans %q", got.Path)
	}
	if list, _ := f.m.Pending(t.Context()); len(list) != 0 {
		t.Errorf("toujours en attente : %+v", list)
	}
	// L'analyse suivante ne doit rien trouver à changer.
	f.scan()
	if after := f.tracks(); len(after) != 1 || after[0] != got {
		t.Errorf("après analyse :\n%+v\n%+v", after, got)
	}
}

func TestDuplicates(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	tag := map[string]string{"title": "Été", "artist": "Zoé"}
	testaudio.Make(t, filepath.Join(f.root, "a.mp3"), 3, tag, "-b:a", "96k")
	f.scan()
	old := f.tracks()[0]

	// Même son, autres tags : exact. Le morceau existant n'avait pas d'empreinte.
	src, _ := os.ReadFile(filepath.Join(f.root, "a.mp3"))
	same := filepath.Join(dir, "same.mp3")
	os.WriteFile(same, src, 0o644)
	edited, _ := f.send(same, "x.mp3")
	if len(edited.Duplicates) != 1 || !edited.Duplicates[0].Exact || edited.Duplicates[0].Track.ID != old.ID {
		t.Errorf("doublon exact : %+v", edited.Duplicates)
	}
	if err := f.m.Discard(t.Context(), edited.ID); err != nil {
		t.Fatal(err)
	}

	// Meilleure version : probable. Elle prend la place de l'ancienne.
	better := filepath.Join(dir, "b.flac")
	testaudio.Make(t, better, 3, map[string]string{"title": "ete", "artist": "ZOÉ"})
	p, err := f.send(better, "b.flac")
	if err != nil || len(p.Duplicates) != 1 || p.Duplicates[0].Exact {
		t.Fatalf("doublon probable : %+v, %v", p, err)
	}
	got, err := f.m.Import(t.Context(), p.ID, TagPatch{Title: ptr("Été")}, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != old.ID || got.Codec != "flac" || f.exists("a.mp3") || len(f.tracks()) != 1 {
		t.Errorf("remplacement : %+v", got)
	}
	trash, err := f.m.TrashList()
	if err != nil || len(trash) != 1 || trash[0].Path != "a.mp3" || trash[0].Size == 0 {
		t.Fatalf("corbeille : %+v, %v", trash, err)
	}
	if _, err := f.m.Restore(t.Context(), "../incoming"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("identifiant de corbeille douteux : %v", err)
	}
	back, err := f.m.Restore(t.Context(), trash[0].ID)
	if err != nil || back.Path != "a.mp3" || len(f.tracks()) != 2 {
		t.Errorf("restauré : %+v, %v", back, err)
	}
	if trash, _ := f.m.TrashList(); len(trash) != 0 {
		t.Errorf("corbeille : %+v", trash)
	}

	if err := f.m.Trash(t.Context(), got.ID); err != nil {
		t.Fatal(err)
	}
	if f.exists("ZOÉ") || len(f.tracks()) != 1 {
		t.Error("un morceau supprimé laisse des traces")
	}
	if r, _ := f.st.Search(t.Context(), "ete", 5); len(r.Tracks) != 1 {
		t.Errorf("recherche : %+v", r.Tracks)
	}
	if err := f.m.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
}

func TestEdit(t *testing.T) {
	f := newFixture(t)
	for _, n := range []string{"1", "2"} {
		testaudio.Make(t, filepath.Join(f.root, "al", n+".mp3"), 1, map[string]string{"title": n, "track": n, "artist": "the band", "album": "Al", "date": "1990"})
	}
	f.scan()
	one, two := f.tracks()[0], f.tracks()[1]
	got, err := f.m.EditTags(t.Context(), one.ID, TagPatch{Artist: ptr("The Band & Co")})
	if err != nil || got.AlbumID != two.AlbumID || got.AlbumArtist != "the band" || got.Path != one.Path {
		t.Errorf("artiste d'un seul morceau : %+v, %v", got, err)
	}
	// Une simple majuscule doit aussi se voir.
	got, err = f.m.EditTags(t.Context(), two.ID, TagPatch{Artist: ptr("The Band"), AlbumArtist: ptr("The Band"), Year: ptr(0)})
	if err != nil || got.Artist != "The Band" || got.AlbumArtist != "The Band" || got.Year != 0 || got.AlbumID != two.AlbumID {
		t.Errorf("majuscules : %+v, %v", got, err)
	}
	if got, err := f.m.EditTags(t.Context(), two.ID, TagPatch{Title: ptr("2")}); err != nil || got.MtimeNs != f.tracks()[1].MtimeNs {
		t.Errorf("sans changement : %+v, %v", got, err)
	}
	if left, _ := os.ReadDir(f.m.work("tmp")); len(left) != 0 {
		t.Errorf("fichiers temporaires restants : %v", left)
	}
}

func TestCovers(t *testing.T) {
	f := newFixture(t)
	covers, err := media.NewCovers(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	image := func(name, size string) string {
		path := filepath.Join(t.TempDir(), name)
		testaudio.Picture(t, path, size)
		return path
	}
	testaudio.Make(t, filepath.Join(f.root, "al", "1.flac"), 1, map[string]string{"title": "1"})
	f.scan()
	if c := f.tracks()[0].Cover; c != "" {
		t.Errorf("pochette imaginaire : %q", c)
	}
	// Une image ajoutée à côté est vue sans que la musique ait changé.
	png, _ := os.ReadFile(image("a.png", "1500x900"))
	os.WriteFile(filepath.Join(f.root, "al", "Folder.PNG"), png, 0o644)
	f.scan()
	tr := f.tracks()[0]
	folder := tr.Cover
	if folder == "" || store.FolderCoverPath(tr.CoverSource) != filepath.Join("al", "Folder.PNG") {
		t.Fatalf("image du dossier : %+v", tr)
	}
	open := func(source string) int64 {
		t.Helper()
		file, err := covers.Open(t.Context(), f.tracks()[0].Cover, filepath.Join(f.root, source), 300)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		data, _ := io.ReadAll(file)
		if !bytes.HasPrefix(data, []byte("\xff\xd8")) {
			t.Error("la pochette n'est pas un JPEG")
		}
		return int64(len(data))
	}
	open(store.FolderCoverPath(tr.CoverSource))

	webp, _ := os.ReadFile(image("b.webp", "64x64"))
	got, err := f.m.SetCover(t.Context(), tr.ID, webp)
	if err != nil || got.CoverSource != store.CoverEmbedded || got.Cover == folder {
		t.Fatalf("pochette intégrée : %+v, %v", got, err)
	}
	open(got.Path)
	f.scan()
	if f.tracks()[0].Cover != got.Cover {
		t.Error("l'analyse change la pochette")
	}
	if _, err := f.m.SetCover(t.Context(), tr.ID, []byte("<svg>")); !errors.Is(err, media.ErrBadImage) {
		t.Errorf("mauvaise image : %v", err)
	}
}

func TestReceiveRefusals(t *testing.T) {
	f := newFixture(t)
	for name, want := range map[string]error{"a.exe": ErrUnsupported, "": ErrUnsupported, "a.mp3": ErrUnreadable} {
		if _, err := f.m.Receive(t.Context(), name, 4, strings.NewReader("rien")); err != want {
			t.Errorf("%q : %v", name, err)
		}
	}
	if _, err := f.m.Receive(t.Context(), "a.mp3", MaxUpload+1, strings.NewReader("")); err != ErrTooLarge {
		t.Errorf("trop gros : %v", err)
	}
	if left, _ := os.ReadDir(f.m.work("tmp")); len(left) != 0 {
		t.Errorf("restes : %v", left)
	}
	testaudio.Make(t, filepath.Join(f.root, "1.mp3"), 1, nil)
	f.scan()
	os.RemoveAll(filepath.Join(f.root, "1.mp3"))
	os.RemoveAll(f.m.work())
	if _, err := f.m.Receive(t.Context(), "a.mp3", 4, strings.NewReader("rien")); err != ErrUnplugged {
		t.Errorf("disque débranché : %v", err)
	}
}
