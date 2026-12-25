package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	// Espace, « ? » et « # » vérifient que le chemin est bien échappé.
	s, err := Open(filepath.Join(t.TempDir(), "ma base #1 ?.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func save(t *testing.T, s *Store, path, title, artist, album, albumArtist string) {
	t.Helper()
	err := s.SaveTrack(context.Background(), ScannedTrack{
		Track:       Track{Path: path, Title: title, Artist: artist, Album: album, Codec: "flac", DurationMs: 1000},
		AlbumArtist: albumArtist,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	for i := range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if _, err := s.CreateUser(t.Context(), "Zoé", "x", true); err != nil {
				t.Fatal(err)
			}
		} else if users, err := s.Users(t.Context()); err != nil || len(users) != 1 {
			t.Fatalf("comptes : %v, %v", users, err)
		}
		s.Close()
	}
}

func TestUsersAndSessions(t *testing.T) {
	s, ctx := open(t), t.Context()
	admin, err := s.CreateUser(ctx, "Zoé", "h1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(ctx, "zoÉ", "h", false); !errors.Is(err, ErrConflict) {
		t.Errorf("doublon : %v", err)
	}
	if err := s.DeleteUser(ctx, admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("dernier administrateur : %v", err)
	}
	if _, _, err := s.Credentials(ctx, "ZOÉ"); err != nil {
		t.Errorf("la suppression refusée a eu un effet : %v", err)
	}
	for _, token := range []string{"a", "b"} {
		if err := s.CreateSession(ctx, admin.ID, []byte(token), token); err != nil {
			t.Fatal(err)
		}
	}
	_, idA, err := s.UseSession(ctx, []byte("a"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(ctx, admin.ID, "h2", idA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.UseSession(ctx, []byte("a"), time.Hour); err != nil {
		t.Errorf("la session gardée est fermée : %v", err)
	}
	if _, _, err := s.UseSession(ctx, []byte("b"), time.Hour); !errors.Is(err, ErrNotFound) {
		t.Errorf("l'autre session est restée ouverte : %v", err)
	}
	if _, _, err := s.UseSession(ctx, []byte("a"), -time.Hour); !errors.Is(err, ErrNotFound) {
		t.Errorf("session expirée acceptée : %v", err)
	}
}

func TestSearch(t *testing.T) {
	s, ctx := open(t), t.Context()
	save(t, s, "1", "L'Été indien", "Joe Dassin", "Best of", "Joe Dassin")
	save(t, s, "2", "Duo", "Édith Piaf", "Ensemble", "Artistes divers")
	for _, tc := range []struct {
		q                       string
		artists, albums, tracks int
	}{
		{"ete", 0, 0, 1},
		{"DASS joe", 1, 1, 1},
		{"edith", 1, 0, 1},
		{"divers", 1, 1, 1},
		{"dassin edith", 0, 0, 0},
		{`" OR * ) NEAR(`, 0, 0, 0},
		{"", 0, 0, 0},
	} {
		r, err := s.Search(ctx, tc.q, 10)
		if err != nil {
			t.Errorf("%q : %v", tc.q, err)
		} else if len(r.Artists) != tc.artists || len(r.Albums) != tc.albums || len(r.Tracks) != tc.tracks {
			t.Errorf("%q : %d artistes, %d albums, %d morceaux", tc.q, len(r.Artists), len(r.Albums), len(r.Tracks))
		}
	}
}

func TestBrowse(t *testing.T) {
	s, ctx := open(t), t.Context()
	all := Page{Limit: 10}
	save(t, s, "z", "Z", "Zebda", "Zed", "Zebda")
	save(t, s, "e", "E", "Édith", "Eden", "Édith")
	artists, err := s.Artists(ctx, all)
	if err != nil || len(artists) != 2 || artists[0].Name != "Édith" || artists[0].Albums != 1 || artists[0].Tracks != 1 {
		t.Fatalf("artistes : %+v, %v", artists, err)
	}
	tracks, _ := s.Tracks(ctx, artists[0].ID, all)
	if len(tracks) != 1 || tracks[0].Title != "E" {
		t.Fatalf("morceaux de l'artiste : %+v", tracks)
	}
	before := tracks[0].ID

	if err := s.SetMissing(ctx, []string{"e"}, true); err != nil {
		t.Fatal(err)
	}
	artists, _ = s.Artists(ctx, all)
	albums, _ := s.Albums(ctx, 0, all)
	search, _ := s.Search(ctx, "edith", 10)
	if len(artists) != 1 || len(albums) != 1 || len(search.Artists)+len(search.Albums)+len(search.Tracks) != 0 {
		t.Errorf("un morceau absent reste visible : %v %v %v", artists, albums, search)
	}
	if _, err := s.Track(ctx, before); !errors.Is(err, ErrNotFound) {
		t.Errorf("morceau absent : %v", err)
	}

	// Revenu avec un autre artiste : même identifiant, ancien artiste retiré.
	save(t, s, "e", "E", "Eddy", "Eden", "Eddy")
	if err := s.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if tr, err := s.Track(ctx, before); err != nil || tr.Artist != "Eddy" {
		t.Errorf("morceau modifié : %+v, %v", tr, err)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM artists`).Scan(&n)
	if n != 2 {
		t.Errorf("%d artistes en base", n)
	}
}
