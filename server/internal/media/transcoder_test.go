package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeFFmpeg remplace ffmpeg par un script piloté par des fichiers : il écrit
// « debut », attend que <source>.go existe, puis écrit « fin ».
func fakeFFmpeg(t *testing.T) (src func(name string) Source, finish func(name string)) {
	t.Helper()
	bin, dir := t.TempDir(), t.TempDir()
	script := `#!/bin/sh
prev=""
for a in "$@"; do [ "$prev" = "-i" ] && in="${a#file:}"; prev="$a"; done
echo x >> "$in.runs"
printf debut
while [ ! -e "$in.go" ]; do sleep 0.02; done
[ -e "$in.fail" ] && exit 1
printf fin
`
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	src = func(name string) Source { return Source{Path: filepath.Join(dir, name+".flac"), Channels: 2} }
	finish = func(name string) { os.WriteFile(src(name).Path+".go", nil, 0o644) }
	return src, finish
}

func newTranscoder(t *testing.T, parallel int, maxBytes int64) *Transcoder {
	t.Helper()
	tr, err := NewTranscoder(Config{Dir: t.TempDir(), MaxBytes: maxBytes, Parallel: parallel})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tr.Close)
	return tr
}

func openLive(t *testing.T, tr *Transcoder, src Source, start time.Duration) *Stream {
	t.Helper()
	f, s, err := tr.Open(src, 128, start)
	if err != nil || f != nil {
		t.Fatalf("Open : fichier %v, erreur %v", f, err)
	}
	t.Cleanup(s.Close)
	return s
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("n'arrive pas : %s", what)
}

func runs(src Source) int {
	b, _ := os.ReadFile(src.Path + ".runs")
	return bytes.Count(b, []byte("x"))
}

func read(t *testing.T, s *Stream) string {
	t.Helper()
	var b bytes.Buffer
	if err := s.Copy(t.Context(), &b, func() {}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func tmpFiles(tr *Transcoder) int {
	m, _ := filepath.Glob(filepath.Join(tr.cfg.Dir, "*.tmp"))
	return len(m)
}

func TestSharedConversionThenCache(t *testing.T) {
	src, finish := fakeFFmpeg(t)
	tr, a := newTranscoder(t, 2, 1e9), src("a")
	one, two := openLive(t, tr, a, 0), openLive(t, tr, a, 0)
	if err := one.Wait(t.Context()); err != nil { // lisible avant la fin
		t.Fatal(err)
	}
	finish("a")
	if x, y := read(t, one), read(t, two); x != "debutfin" || y != "debutfin" {
		t.Errorf("lu %q et %q", x, y)
	}
	eventually(t, "mise en cache", func() bool { return tr.Cached(a, 128) })
	f, _, err := tr.Open(a, 128, 0)
	if err != nil || f == nil {
		t.Fatalf("cache ignoré : %v", err)
	}
	f.Close()
	if n := runs(a); n != 1 {
		t.Errorf("%d conversions au lieu d'une", n)
	}
	a.MtimeNs = 5
	if tr.Cached(a, 128) || tr.Cached(src("a"), 96) {
		t.Error("le cache confond des versions différentes")
	}
}

func TestListenerPreemptsBackground(t *testing.T) {
	src, finish := fakeFFmpeg(t)
	tr := newTranscoder(t, 1, 1e9)
	if err := tr.Prepare(src("fond"), 128); err != nil {
		t.Fatal(err)
	}
	eventually(t, "préparation démarrée", func() bool { return runs(src("fond")) == 1 })
	s := openLive(t, tr, src("ecoute"), 0)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := s.Wait(ctx); err != nil {
		t.Fatalf("l'écoute attend derrière une préparation : %v", err)
	}
	// Une autre écoute attend, sans interrompre la première.
	other := openLive(t, tr, src("autre"), 0)
	finish("ecoute")
	finish("autre")
	if x, y := read(t, s), read(t, other); x != "debutfin" || y != "debutfin" {
		t.Errorf("lu %q et %q", x, y)
	}
	if tr.Cached(src("fond"), 128) {
		t.Error("la préparation interrompue est dans le cache")
	}
}

func TestAbandonedConversions(t *testing.T) {
	src, finish := fakeFFmpeg(t)
	tr := newTranscoder(t, 1, 1e9)
	// Un flux partiel abandonné s'arrête et ne laisse rien.
	partial := openLive(t, tr, src("a"), 30*time.Second)
	if err := partial.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	partial.Close()
	eventually(t, "nettoyage du flux partiel", func() bool { return tmpFiles(tr) == 0 })
	// Une conversion complète abandonnée se termine pour le cache.
	full := openLive(t, tr, src("a"), 0)
	if err := full.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	full.Close()
	finish("a")
	eventually(t, "mise en cache", func() bool { return tr.Cached(src("a"), 128) })
}

func TestFailure(t *testing.T) {
	src, finish := fakeFFmpeg(t)
	tr := newTranscoder(t, 1, 1e9)
	os.WriteFile(src("a").Path+".fail", nil, 0o644)
	finish("a")
	s := openLive(t, tr, src("a"), 0)
	if err := s.Copy(t.Context(), &bytes.Buffer{}, func() {}); err == nil {
		t.Error("une conversion ratée passe pour complète")
	}
	s.Close()
	if tr.Cached(src("a"), 128) || tmpFiles(tr) != 0 {
		t.Error("une conversion ratée laisse des fichiers")
	}
}

func TestPrepareLimit(t *testing.T) {
	src, _ := fakeFFmpeg(t)
	tr := newTranscoder(t, 1, 1e9)
	var err error
	for i := range maxQueuedPrepares + 2 {
		err = tr.Prepare(src(string(rune('a'+i))), 128)
	}
	if !errors.Is(err, ErrBusy) {
		t.Errorf("file illimitée : %v", err)
	}
}

func TestEviction(t *testing.T) {
	src, finish := fakeFFmpeg(t)
	tr := newTranscoder(t, 1, 20) // place pour deux résultats de 8 octets
	for i, name := range []string{"a", "b", "c"} {
		finish(name)
		read(t, openLive(t, tr, src(name), 0))
		eventually(t, "mise en cache", func() bool { return tr.Cached(src(name), 128) })
		if i == 1 { // « a » vient d'être réécouté : « b » devient le plus ancien
			old := time.Now().Add(-time.Hour)
			for _, n := range []string{"a", "b"} {
				os.Chtimes(tr.cachePath(cacheKey(src(n), 128)), old, old)
			}
			f, _, _ := tr.Open(src("a"), 128, 0)
			f.Close()
		}
	}
	eventually(t, "suppression de b", func() bool { return !tr.Cached(src("b"), 128) })
	if !tr.Cached(src("a"), 128) || !tr.Cached(src("c"), 128) {
		t.Error("le mauvais fichier a été supprimé")
	}
}

func TestClose(t *testing.T) {
	src, _ := fakeFFmpeg(t)
	tr := newTranscoder(t, 1, 1e9)
	running, queued := openLive(t, tr, src("a"), 0), openLive(t, tr, src("b"), 0)
	running.Wait(t.Context())
	tr.Close()
	for _, s := range []*Stream{running, queued} {
		if err := s.Copy(t.Context(), &bytes.Buffer{}, func() {}); err == nil {
			t.Error("flux terminé normalement malgré l'arrêt")
		}
		s.Close()
	}
	if tmpFiles(tr) != 0 {
		t.Error("fichiers temporaires restants")
	}
}
