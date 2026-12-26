package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrBusy   = errors.New("trop de conversions en attente")
	errClosed = errors.New("serveur en cours d'arrêt")
)

const maxQueuedPrepares = 20

// Source identifie le contenu à convertir. Taille et date font partie de
// l'identité : un fichier modifié est reconverti.
type Source struct {
	Path          string
	Size, MtimeNs int64
	Channels      int
}

type Config struct {
	Dir        string // doit être réservé au cache
	MaxBytes   int64
	Parallel   int // conversions simultanées
	Complexity int // effort d'encodage Opus, de 0 à 10
}

// Transcoder convertit en Ogg Opus et garde les résultats en cache.
//
// Chaque conversion écrit dans un fichier temporaire que tous les auditeurs
// lisent à leur rythme pendant qu'il grandit. Une conversion écoutée est
// toujours prioritaire sur une conversion que personne n'écoute.
type Transcoder struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	jobs    map[string]*job // conversions qu'une nouvelle demande peut rejoindre
	queue   []*job
	running []*job
	evictMu sync.Mutex
}

// job est protégé par Transcoder.mu, sauf les champs fixés à la création.
type job struct {
	key     string
	src     Source
	quality Quality
	start   time.Duration
	keep    bool // le résultat va en cache (conversion depuis le début)

	ctx      context.Context
	cancel   context.CancelFunc
	prepared bool // demandée à l'avance, à faire même sans auditeur
	dropped  bool
	readers  int
	file     *os.File
	size     int64
	done     bool
	err      error
	changed  chan struct{} // fermé puis remplacé à chaque progrès
}

func NewTranscoder(cfg Config) (*Transcoder, error) {
	cfg.Parallel = max(cfg.Parallel, 1)
	if err := os.MkdirAll(cfg.Dir, 0o750); err != nil {
		return nil, err
	}
	// Restes d'un arrêt brutal.
	stale, err := filepath.Glob(filepath.Join(cfg.Dir, "*.tmp"))
	if err != nil {
		return nil, err
	}
	for _, path := range stale {
		os.Remove(path)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Transcoder{cfg: cfg, ctx: ctx, cancel: cancel, jobs: map[string]*job{}}, nil
}

// Close arrête les conversions en cours et attend leur fin.
func (t *Transcoder) Close() {
	t.mu.Lock()
	t.cancel()
	for _, j := range t.queue {
		t.settle(j, errClosed)
	}
	t.queue = nil
	t.mu.Unlock()
	t.wg.Wait()
}

func cacheKey(src Source, q Quality) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d\x00%d", src.Path, src.Size, src.MtimeNs, q))
	return hex.EncodeToString(sum[:16])
}

func (t *Transcoder) cachePath(key string) string { return filepath.Join(t.cfg.Dir, key+".opus") }

// Cached indique si la conversion complète est déjà disponible.
func (t *Transcoder) Cached(src Source, q Quality) bool {
	_, err := os.Stat(t.cachePath(cacheKey(src, q)))
	return err == nil
}

// Open donne la version convertie : soit un fichier complet déjà en cache, soit
// un flux en cours de conversion, commençant à start. L'un des deux est nil.
// L'appelant doit fermer celui qu'il reçoit.
func (t *Transcoder) Open(src Source, q Quality, start time.Duration) (*os.File, *Stream, error) {
	key := cacheKey(src, q)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ctx.Err() != nil {
		return nil, nil, errClosed
	}
	if f, err := os.Open(t.cachePath(key)); err == nil {
		now := time.Now()
		os.Chtimes(f.Name(), now, now) // la date sert à trouver les moins utilisés
		return f, nil, nil
	}
	j := t.join(key, src, q, start)
	j.readers++
	t.schedule()
	return nil, &Stream{t: t, j: j}, nil
}

// Prepare lance en arrière-plan une conversion qui servira bientôt.
func (t *Transcoder) Prepare(src Source, q Quality) error {
	key := cacheKey(src, q)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ctx.Err() != nil {
		return errClosed
	}
	if t.Cached(src, q) {
		return nil
	}
	if t.jobs[key] == nil && len(t.queue) >= maxQueuedPrepares {
		return ErrBusy
	}
	t.join(key, src, q, 0).prepared = true
	t.schedule()
	return nil
}

func (t *Transcoder) join(key string, src Source, q Quality, start time.Duration) *job {
	if start > 0 {
		key += "@" + start.String()
	}
	j := t.jobs[key]
	if j == nil {
		j = &job{key: key, src: src, quality: q, start: start, keep: start == 0, changed: make(chan struct{})}
		j.ctx, j.cancel = context.WithCancel(t.ctx)
		t.jobs[key] = j
		t.queue = append(t.queue, j)
	}
	return j
}

// schedule démarre ce qui peut l'être. Si des auditeurs attendent, elle
// interrompt les conversions que personne n'écoute.
func (t *Transcoder) schedule() {
	if t.ctx.Err() != nil {
		return
	}
	listened := func(j *job) bool { return j.readers > 0 }
	for len(t.running) < t.cfg.Parallel && len(t.queue) > 0 {
		i := max(slices.IndexFunc(t.queue, listened), 0)
		j := t.queue[i]
		t.queue = slices.Delete(t.queue, i, i+1)
		t.running = append(t.running, j)
		t.wg.Add(1)
		go t.run(j)
	}
	waiting := 0
	for _, j := range t.queue {
		if listened(j) {
			waiting++
		}
	}
	for _, j := range t.running {
		if j.dropped {
			waiting-- // sa place va se libérer
		}
	}
	for _, j := range t.running {
		if waiting > 0 && !j.dropped && !listened(j) {
			t.drop(j)
			waiting--
		}
	}
}

// drop abandonne une conversion en cours que personne n'écoute.
func (t *Transcoder) drop(j *job) {
	j.dropped = true
	j.cancel()
	t.forget(j)
}

func (t *Transcoder) forget(j *job) {
	if t.jobs[j.key] == j {
		delete(t.jobs, j.key)
	}
}

func (j *job) notify() {
	close(j.changed)
	j.changed = make(chan struct{})
}

// settle termine une conversion et libère son fichier s'il ne sert plus.
func (t *Transcoder) settle(j *job, err error) {
	j.done, j.err = true, err
	j.cancel()
	if err != nil || j.keep {
		t.forget(j)
	}
	j.notify()
	t.cleanup(j)
}

func (t *Transcoder) cleanup(j *job) {
	if !j.done || j.readers > 0 {
		return
	}
	t.forget(j)
	if j.file != nil {
		j.file.Close()
		if !j.keep || j.err != nil {
			os.Remove(j.file.Name())
		}
		j.file = nil
	}
}

func (t *Transcoder) release(j *job) {
	t.mu.Lock()
	defer t.mu.Unlock()
	j.readers--
	if j.readers > 0 {
		return
	}
	if j.done {
		t.cleanup(j)
		return
	}
	if i := slices.Index(t.queue, j); i >= 0 {
		if !j.prepared {
			t.queue = slices.Delete(t.queue, i, i+1)
			t.settle(j, context.Canceled)
		}
	} else if !j.keep {
		t.drop(j)
	}
	// Sinon la conversion continue pour le cache, tant que la place est libre.
	t.schedule()
}

func (t *Transcoder) run(j *job) {
	defer t.wg.Done()
	began := time.Now()
	err := t.convert(j)
	if err == nil && j.keep {
		// Écrit sur le disque avant le renommage : une coupure de courant ne
		// doit pas laisser un fichier tronqué dans le cache.
		err = j.file.Sync()
	}

	t.mu.Lock()
	if err == nil && j.keep {
		err = os.Rename(j.file.Name(), t.cachePath(j.key))
	}
	dropped := j.dropped
	t.settle(j, err)
	t.running = slices.DeleteFunc(t.running, func(o *job) bool { return o == j })
	t.schedule()
	t.mu.Unlock()

	switch {
	case err == nil:
		slog.Info("conversion terminée", "fichier", j.src.Path, "kbps", int(j.quality), "durée", time.Since(began).Round(time.Millisecond))
		if j.keep {
			t.evict(t.cachePath(j.key))
		}
	case !dropped && t.ctx.Err() == nil:
		slog.Error("échec de la conversion", "fichier", j.src.Path, "erreur", err)
	}
}

func (t *Transcoder) convert(j *job) error {
	f, err := os.CreateTemp(t.cfg.Dir, "*.tmp")
	if err != nil {
		return err
	}
	t.mu.Lock()
	j.file = f
	t.mu.Unlock()

	args := []string{"-v", "error", "-nostdin", "-threads", "1"}
	if j.start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(j.start.Seconds(), 'f', 3, 64))
	}
	args = append(args, inputArgs(j.src.Path)...)
	args = append(args, "-map", "0:a:0", "-map_metadata", "-1")
	if j.src.Channels > 2 {
		args = append(args, "-ac", "2")
	}
	args = append(args, "-c:a", "libopus", "-b:a", strconv.Itoa(int(j.quality))+"k",
		"-compression_level", strconv.Itoa(t.cfg.Complexity), "-f", "ogg", "pipe:1")

	cmd := exec.CommandContext(j.ctx, "ffmpeg", args...)
	cmd.WaitDelay = 5 * time.Second
	stderr := &head{}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	_, copyErr := io.CopyBuffer(growing{t, j}, struct{ io.Reader }{stdout}, make([]byte, 64<<10))
	if copyErr != nil {
		j.cancel() // disque plein, par exemple : inutile de continuer
	}
	if err := cmd.Wait(); err != nil && copyErr == nil {
		return fmt.Errorf("ffmpeg : %w : %s", err, stderr)
	}
	return copyErr
}

// growing écrit dans le fichier d'une conversion et prévient ses auditeurs.
type growing struct {
	t *Transcoder
	j *job
}

func (g growing) Write(p []byte) (int, error) {
	n, err := g.j.file.Write(p)
	g.t.mu.Lock()
	g.j.size += int64(n)
	g.j.notify()
	g.t.mu.Unlock()
	return n, err
}

// Size donne la place occupée par le cache.
func (t *Transcoder) Size() (total int64) {
	entries, _ := os.ReadDir(t.cfg.Dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			total += info.Size()
		}
	}
	return total
}

// MaxSize donne la place que le cache peut occuper.
func (t *Transcoder) MaxSize() int64 { return t.cfg.MaxBytes }

// evict supprime les conversions les moins récemment utilisées, sauf keep.
func (t *Transcoder) evict(keep string) {
	t.evictMu.Lock()
	defer t.evictMu.Unlock()
	entries, err := os.ReadDir(t.cfg.Dir)
	if err != nil {
		slog.Error("lecture du cache", "erreur", err)
		return
	}
	var files []os.FileInfo
	var total int64
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".opus") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, info)
			total += info.Size()
		}
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, info := range files {
		if total <= t.cfg.MaxBytes {
			return
		}
		path := filepath.Join(t.cfg.Dir, info.Name())
		if path == keep {
			continue
		}
		if err := os.Remove(path); err != nil {
			slog.Error("nettoyage du cache", "erreur", err)
			continue
		}
		total -= info.Size()
	}
}

// Stream lit une conversion pendant qu'elle se fait.
type Stream struct {
	t    *Transcoder
	j    *job
	pos  int64
	once sync.Once
}

func (s *Stream) Close() { s.once.Do(func() { s.t.release(s.j) }) }

// Wait attend les premiers octets, ou l'échec de la conversion.
func (s *Stream) Wait(ctx context.Context) error {
	_, err := s.available(ctx)
	if err == io.EOF {
		return errors.New("la conversion n'a rien produit")
	}
	return err
}

// available attend qu'il y ait des octets à lire après pos.
func (s *Stream) available(ctx context.Context) (int64, error) {
	for {
		s.t.mu.Lock()
		n, done, err, changed := s.j.size-s.pos, s.j.done, s.j.err, s.j.changed
		s.t.mu.Unlock()
		switch {
		case n > 0:
			return n, nil
		case done && err != nil:
			return 0, err
		case done:
			return 0, io.EOF
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

// Copy envoie tout le flux vers w, en appelant flush après chaque morceau.
func (s *Stream) Copy(ctx context.Context, w io.Writer, flush func()) error {
	buf := make([]byte, 64<<10)
	for {
		n, err := s.available(ctx)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// Le fichier reste ouvert tant que ce Stream n'est pas fermé.
		read, err := s.j.file.ReadAt(buf[:min(n, int64(len(buf)))], s.pos)
		if err != nil {
			return err
		}
		s.pos += int64(read)
		if _, err := w.Write(buf[:read]); err != nil {
			return err
		}
		flush()
	}
}
