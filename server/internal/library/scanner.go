// Package library met la base à jour d'après les fichiers du disque.
package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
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

	mu     sync.Mutex
	status Status
}

func NewScanner(root string, st *store.Store) *Scanner {
	return &Scanner{root: root, store: st, status: Status{Errors: []FileError{}}}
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
	covers := map[string]string{} // image de chaque dossier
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
		isCover := coverRank(d.Name()) > 0
		if !d.Type().IsRegular() || !isCover && !media.Supported(path) {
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
		if isCover {
			dir := filepath.Dir(rel)
			if coverRank(d.Name()) > coverRank(store.FolderCoverPath(covers[dir])) {
				covers[dir] = store.FolderCover(rel, info.ModTime().UnixNano())
			}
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
	if !incomplete {
		// Images ajoutées, remplacées ou retirées sans que la musique ait changé.
		stale := map[string]string{}
		for path := range seen {
			k, ok := known[path]
			if cover := covers[filepath.Dir(path)]; ok && k.CoverSource != store.CoverEmbedded && k.CoverSource != cover {
				stale[path] = cover
			}
		}
		if err := s.store.SetCovers(ctx, stale); err != nil {
			return err
		}
	}
	if err := s.probeAll(ctx, changed, covers); err != nil {
		return err
	}
	return s.store.Prune(ctx)
}

// probeAll analyse les fichiers en parallèle et les enregistre un par un.
func (s *Scanner) probeAll(ctx context.Context, files []file, covers map[string]string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	todo := make(chan file)
	results := make(chan store.Track)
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
				t, _, err := inspect(ctx, s.root, f.path, covers[filepath.Dir(f.path)])
				if err != nil {
					if ctx.Err() == nil {
						s.fail(f.path, err)
					}
					continue
				}
				select {
				case results <- t:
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
		if _, failure = s.store.SaveTrack(ctx, t); failure != nil {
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
