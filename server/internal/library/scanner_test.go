package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/testaudio"
)

func TestScan(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewScanner(root, st)
	scan := func() (Status, error) {
		t.Helper()
		run, err := s.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Begin(); err != ErrRunning {
			t.Errorf("deux analyses à la fois : %v", err)
		}
		err = run(t.Context())
		return s.Status(), err
	}
	one, two := filepath.Join(root, "d", "un.flac"), filepath.Join(root, "Deux.mp3")
	testaudio.Make(t, one, 1, map[string]string{"title": "Un", "artist": "A", "album": "Al", "track": "3/12", "date": "1998-05-20", "compilation": "1"})
	testaudio.Make(t, two, 1, nil)
	os.WriteFile(filepath.Join(root, "._un.mp3"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "casse.mp3"), []byte("pas du son"), 0o644)
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644)

	got, err := scan()
	if err != nil || got.Found != 3 || got.Saved != 2 || got.Failed != 1 || got.Errors[0].Path != "casse.mp3" {
		t.Fatalf("première analyse : %+v, %v", got, err)
	}
	tracks, _ := st.Tracks(t.Context(), 0, store.Page{Limit: 10})
	if len(tracks) != 2 || tracks[0].Title != "Deux" || tracks[0].Artist != "Artiste inconnu" || tracks[1].TrackNo != 3 ||
		tracks[1].AlbumArtist != "Artistes divers" || tracks[1].Year != 1998 {
		t.Fatalf("morceaux : %+v", tracks)
	}
	if al, _, err := st.Album(t.Context(), tracks[1].AlbumID); err != nil || al.Artist != "Artistes divers" || al.Year != 1998 {
		t.Errorf("album : %+v, %v", al, err)
	}
	os.Remove(filepath.Join(root, "casse.mp3"))

	if got, err := scan(); err != nil || got.Pending != 0 {
		t.Errorf("fichiers inchangés analysés de nouveau : %+v, %v", got, err)
	}
	os.Chtimes(two, time.Now(), time.Now().Add(time.Hour))
	if got, err := scan(); err != nil || got.Saved != 1 {
		t.Errorf("fichier modifié : %+v, %v", got, err)
	}

	aside := filepath.Join(t.TempDir(), "un.flac")
	os.Rename(one, aside)
	if got, err := scan(); err != nil || got.Missing != 1 {
		t.Errorf("fichier disparu : %+v, %v", got, err)
	}
	os.Rename(aside, one)
	if got, err := scan(); err != nil || got.Pending != 0 {
		t.Errorf("fichier revenu : %+v, %v", got, err)
	}
	after, _ := st.Tracks(t.Context(), 0, store.Page{Limit: 10})
	if len(after) != 2 || after[0].ID != tracks[0].ID || after[1].ID != tracks[1].ID {
		t.Errorf("identifiers modifiés : %+v", after)
	}

	// Disque débranché : le point de montage est là, mais vide.
	os.RemoveAll(filepath.Join(root, "d"))
	os.Remove(two)
	if _, err := scan(); err == nil {
		t.Error("bibliothèque vide acceptée")
	}
	if left, _ := st.Tracks(t.Context(), 0, store.Page{Limit: 10}); len(left) != 2 {
		t.Errorf("%d morceaux restants", len(left))
	}
}
