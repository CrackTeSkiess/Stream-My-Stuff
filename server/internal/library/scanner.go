// Package library met la base à jour d'après les fichiers du disque.
package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
)

var ErrRunning = errors.New("une analyse est déjà en cours")

const (
	workers   = 2
	maxErrors = 100
)

// Status décrit l'analyse en cours ou la dernière terminée.
type Status struct {
	Running    bool        `json:"running"`
	StartedAt  *time.Time  `json:"startedAt,omitempty"`
	FinishedAt *time.Time  `json:"finishedAt,omitempty"`
	Found      int         `json:"found"`   // fichiers audio présents
	Pending    int         `json:"pending"` // nouveaux ou modifiés
	Saved      int         `json:"saved"`
	Missing    int         `json:"missing"` // disparus depuis la dernière analyse
	Failed     int         `json:"failed"`
	Errors     []FileError `json:"errors"` // les premiers échecs
	Error      string      `json:"error,omitempty"`
}

type FileError struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type Scanner struct {
	root  string
	store *store.Store
	probe func(context.Context, string) (media.Info, error)

	mu     sync.Mutex
	status Status
}

func NewScanner(root string, st *store.Store) *Scanner {
	return &Scanner{root: root, store: st, probe: media.Probe, status: Status{Errors: []FileError{}}}
}

func (s *Scanner) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	st.Errors = append([]FileError{}, st.Errors...)
	return st
}

func (s *Scanner) update(fn func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.status)
}

// Begin réserve l'analyse. La fonction renvoyée la fait, et doit être appelée.
func (s *Scanner) Begin() (func(context.Context) error, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running {
		return nil, ErrRunning
	}
	now := time.Now().UTC()
	s.status = Status{Running: true, StartedAt: &now, Errors: []FileError{}}
	return func(ctx context.Context) error {
		err := s.scan(ctx)
		s.update(func(st *Status) {
			end := time.Now().UTC()
			st.Running, st.FinishedAt = false, &end
			if err != nil {
				st.Error = err.Error()
			}
		})
		st := s.Status()
		if err != nil {
			slog.Error("analyse interrompue", "erreur", err)
		} else {
			slog.Info("analyse terminée", "fichiers", st.Found, "enregistrés", st.Saved, "disparus", st.Missing, "échecs", st.Failed)
		}
		return err
	}, nil
}

type file struct {
	path        string // relatif à la racine
	size, mtime int64
}

func (s *Scanner) scan(ctx context.Context) error {
	known, err := s.store.KnownFiles(ctx)
	if err != nil {
		return err
	}
	var changed []file
	var back []string
	seen := map[string]bool{}
	incomplete := false
	err = filepath.WalkDir(s.root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == s.root {
				return err
			}
			incomplete = true
			s.fail(path, err)
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && path != s.root {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil // notamment les « ._titre.mp3 » créés par macOS
		}
		if !d.Type().IsRegular() || !media.Supported(path) {
			return nil
		}
		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			incomplete = true
			s.fail(path, err)
			return nil
		}
		seen[rel] = true
		f := file{rel, info.Size(), info.ModTime().UnixNano()}
		switch k, ok := known[rel]; {
		case !ok || k.Size != f.size || k.MtimeNs != f.mtime:
			changed = append(changed, f)
		case k.Missing:
			back = append(back, rel)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("lecture de la bibliothèque : %w", err)
	}

	var gone []string
	present := 0
	for path, k := range known {
		if !k.Missing {
			present++
			if !seen[path] {
				gone = append(gone, path)
			}
		}
	}
	if len(seen) == 0 && present > 0 {
		return errors.New("la bibliothèque est vide alors qu'elle contenait des morceaux : le disque est-il branché ?")
	}
	if incomplete {
		gone = nil // on ne sait pas ce que contiennent les dossiers illisibles
	}
	s.update(func(st *Status) { st.Found, st.Pending, st.Missing = len(seen), len(changed), len(gone) })
	if err := s.store.SetMissing(ctx, gone, true); err != nil {
		return err
	}
	if err := s.store.SetMissing(ctx, back, false); err != nil {
		return err
	}
	if err := s.probeAll(ctx, changed); err != nil {
		return err
	}
	return s.store.Prune(ctx)
}

// probeAll analyse les fichiers en parallèle et les enregistre un par un.
func (s *Scanner) probeAll(ctx context.Context, files []file) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	todo := make(chan file)
	results := make(chan store.ScannedTrack)
	go func() {
		defer close(todo)
		for _, f := range files {
			select {
			case todo <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for f := range todo {
				info, err := s.probe(ctx, filepath.Join(s.root, f.path))
				if err != nil {
					if ctx.Err() == nil {
						s.fail(f.path, err)
					}
					continue
				}
				select {
				case results <- describe(f, info):
				case <-ctx.Done():
				}
			}
		})
	}
	go func() { wg.Wait(); close(results) }()
	var failure error
	for t := range results {
		if failure != nil {
			continue // vide le canal pour laisser les analyses s'arrêter
		}
		if failure = s.store.SaveTrack(ctx, t); failure != nil {
			cancel()
			continue
		}
		s.update(func(st *Status) { st.Saved++ })
	}
	if failure != nil {
		return failure
	}
	return ctx.Err()
}

func (s *Scanner) fail(path string, err error) {
	slog.Warn("fichier ignoré", "fichier", path, "erreur", err)
	s.update(func(st *Status) {
		st.Failed++
		if len(st.Errors) < maxErrors {
			st.Errors = append(st.Errors, FileError{path, err.Error()})
		}
	})
}

// describe complète les tags manquants avec des valeurs lisibles.
func describe(f file, info media.Info) store.ScannedTrack {
	tag := func(fallback string, names ...string) string {
		for _, n := range names {
			if v := info.Tags[n]; v != "" {
				return v
			}
		}
		return fallback
	}
	name := filepath.Base(f.path)
	artist := tag("Artiste inconnu", "artist")
	albumFallback := artist
	if tag("", "compilation", "tcmp") == "1" {
		albumFallback = "Artistes divers"
	}
	return store.ScannedTrack{
		Track: store.Track{
			Path: f.path, Size: f.size, MtimeNs: f.mtime,
			Title:      tag(strings.TrimSuffix(name, filepath.Ext(name)), "title"),
			Artist:     artist,
			Album:      tag("Album inconnu", "album"),
			TrackNo:    leadingInt(tag("", "track", "tracknumber")),
			DiscNo:     leadingInt(tag("", "disc", "discnumber")),
			Genre:      tag("", "genre"),
			Codec:      info.Codec,
			Bitrate:    info.Bitrate,
			SampleRate: info.SampleRate,
			Channels:   info.Channels,
			DurationMs: info.Duration.Milliseconds(),
		},
		AlbumArtist: tag(albumFallback, "album_artist", "albumartist", "album artist"),
		Year:        leadingInt(tag("", "date", "year", "originaldate")),
	}
}

// leadingInt lit le nombre au début de « 3/12 » ou « 1998-05-20 ».
func leadingInt(s string) int {
	end := 0
	for end < len(s) && end < 9 && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}
