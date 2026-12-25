package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/tags"
)

const (
	// MaxUpload est la taille maximale d'un fichier envoyé.
	MaxUpload = 2 << 30
	// reserve est la place toujours laissée libre sur le disque.
	reserve = 500 << 20
	// Dossier de travail, sur le même disque que la musique pour que les
	// déplacements soient immédiats. L'analyse ignore les noms en « . ».
	workDir = ".stream-my-stuff"
)

var (
	ErrUnsupported = errors.New("seuls les fichiers FLAC et MP3 sont acceptés")
	ErrTooLarge    = errors.New("ce fichier est trop gros")
	ErrDiskFull    = errors.New("il n'y a plus assez de place sur le disque")
	ErrUnreadable  = errors.New("ce fichier ne contient pas de son lisible")
	ErrWaiting     = errors.New("ce morceau est déjà en attente d'ajout")
	ErrUnplugged   = errors.New("le dossier de musique est vide, son disque est peut-être débranché")
	ErrMismatch    = errors.New("le fichier modifié ne correspondait pas à ce qui était demandé, l'original a été gardé")
)

// InvalidTags explique pourquoi des tags sont refusés.
type InvalidTags string

func (e InvalidTags) Error() string { return string(e) }

// Manager modifie les fichiers de la bibliothèque et tient la base à jour.
type Manager struct {
	root  string
	store *store.Store
	mu    sync.Mutex // une seule modification de fichiers à la fois
}

// NewManager prépare le dossier de travail et retire les restes d'un arrêt brutal.
func NewManager(ctx context.Context, root string, st *store.Store) (*Manager, error) {
	m := &Manager{root: root, store: st}
	uploads, err := st.Uploads(ctx)
	if err != nil {
		return nil, err
	}
	waiting := map[string]bool{}
	for _, u := range uploads {
		waiting[u.File] = true
	}
	for _, dir := range []string{"tmp", "incoming"} {
		entries, _ := os.ReadDir(m.work(dir)) // absent au premier démarrage
		for _, e := range entries {
			if dir == "tmp" || !waiting[e.Name()] {
				os.Remove(m.work(dir, e.Name()))
			}
		}
	}
	return m, nil
}

func (m *Manager) work(parts ...string) string {
	return filepath.Join(append([]string{m.root, workDir}, parts...)...)
}

// createTemp crée un fichier de travail portant l'extension ext.
func (m *Manager) createTemp(ext string) (*os.File, error) {
	if err := os.MkdirAll(m.work("tmp"), 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(m.work("tmp"), "*"+ext)
	if err != nil {
		return nil, err
	}
	return f, f.Chmod(0o644) // lisible par les autres programmes, comme le reste de la musique
}

// ---- Tags ----

// TagPatch liste les tags à changer ; nil laisse la valeur actuelle.
type TagPatch struct {
	Title, Artist, Album, AlbumArtist, Genre *string
	TrackNo, DiscNo, Year                    *int
}

// apply donne le morceau tel qu'il doit devenir.
func (p TagPatch) apply(t store.Track) (store.Track, error) {
	for _, f := range []struct {
		name     string
		to       *string
		from     *string
		required bool
	}{
		{"Le titre", &t.Title, p.Title, true},
		{"L'artiste", &t.Artist, p.Artist, true},
		{"L'album", &t.Album, p.Album, true},
		{"L'artiste de l'album", &t.AlbumArtist, p.AlbumArtist, true},
		{"Le genre", &t.Genre, p.Genre, false},
	} {
		if f.from == nil {
			continue
		}
		v := strings.TrimSpace(*f.from)
		switch {
		case v == "" && f.required:
			return t, InvalidTags(f.name + " ne peut pas être vide.")
		case utf8.RuneCountInString(v) > 300:
			return t, InvalidTags(f.name + " est trop long.")
		case strings.ContainsFunc(v, unicode.IsControl) || !utf8.ValidString(v):
			return t, InvalidTags(f.name + " contient un caractère interdit.")
		}
		*f.to = v
	}
	for _, f := range []struct {
		name string
		to   *int
		from *int
		max  int
	}{
		{"Le numéro de piste", &t.TrackNo, p.TrackNo, 999},
		{"Le numéro de disque", &t.DiscNo, p.DiscNo, 999},
		{"L'année", &t.Year, p.Year, 9999},
	} {
		if f.from == nil {
			continue
		}
		if *f.from < 0 || *f.from > f.max {
			return t, InvalidTags(f.name + " est invalide.")
		}
		*f.to = *f.from
	}
	return t, nil
}

// diff liste les tags à écrire pour passer de cur à want.
func diff(cur, want store.Track, info media.Info) map[tags.Field]string {
	number := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	changes := map[tags.Field]string{}
	set := func(f tags.Field, before, after string) {
		if before != after {
			changes[f] = after
		}
	}
	set(tags.Title, cur.Title, want.Title)
	set(tags.Artist, cur.Artist, want.Artist)
	set(tags.Album, cur.Album, want.Album)
	set(tags.AlbumArtist, cur.AlbumArtist, want.AlbumArtist)
	set(tags.TrackNo, number(cur.TrackNo), number(want.TrackNo))
	set(tags.DiscNo, number(cur.DiscNo), number(want.DiscNo))
	set(tags.Year, number(cur.Year), number(want.Year))
	set(tags.Genre, cur.Genre, want.Genre)
	// Sans tag, l'artiste de l'album suit celui du morceau. L'écrire évite que
	// changer l'artiste d'un seul morceau le fasse sortir de son album.
	if cur.Artist != want.Artist && want.Artist != want.AlbumArtist && !hasAlbumArtist(info) {
		changes[tags.AlbumArtist] = want.AlbumArtist
	}
	return changes
}

// rewrite applique des changements au fichier path. L'original n'est remplacé
// qu'après avoir vérifié la copie : même son, et tags attendus.
func (m *Manager) rewrite(ctx context.Context, path, hash string, want store.Track, c tags.Changes) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	if err := m.checkSpace(st.Size() + int64(len(c.Cover))); err != nil {
		return err
	}
	tmp, err := m.createTemp(filepath.Ext(path))
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := tags.Rewrite(tmp, src, want.Codec, c); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	info, err := media.Probe(ctx, tmp.Name())
	if err != nil {
		return fmt.Errorf("vérification : %w", err)
	}
	after, err := media.Fingerprint(ctx, tmp.Name())
	if err != nil {
		return fmt.Errorf("vérification : %w", err)
	}
	got := describe(filepath.Base(path), info)
	if after != hash || len(diff(got, want, info)) > 0 || c.Cover != nil && !info.HasCover {
		slog.Error("modification annulée", "fichier", path, "son identique", after == hash, "écarts", diff(got, want, info))
		return ErrMismatch
	}
	return os.Rename(tmp.Name(), path)
}

// edit modifie un morceau de la bibliothèque et renvoie son nouvel état.
func (m *Manager) edit(ctx context.Context, id int64, patch TagPatch, cover []byte) (store.Track, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.store.Track(ctx, id)
	if err != nil {
		return t, err
	}
	folder := folderCover(m.root, filepath.Dir(t.Path))
	cur, info, err := inspect(ctx, m.root, t.Path, folder)
	if err != nil {
		return t, err
	}
	want, err := patch.apply(cur)
	if err != nil {
		return t, err
	}
	path := filepath.Join(m.root, t.Path)
	if t.AudioHash == "" || cur.MtimeNs != t.MtimeNs {
		if t.AudioHash, err = media.Fingerprint(ctx, path); err != nil {
			return t, err
		}
	}
	if c := (tags.Changes{Text: diff(cur, want, info), Cover: cover}); !c.Empty() {
		if err := m.rewrite(ctx, path, t.AudioHash, want, c); err != nil {
			return t, err
		}
		// Le fichier est remplacé : la base doit suivre même si le client part.
		ctx = context.WithoutCancel(ctx)
		if cur, _, err = inspect(ctx, m.root, t.Path, folder); err != nil {
			return t, err
		}
	}
	cur.AudioHash = t.AudioHash
	if _, err := m.store.SaveTrack(ctx, cur); err != nil {
		return t, err
	}
	if t, err = m.store.Track(ctx, id); err != nil {
		return t, err
	}
	if patch.Year != nil && t.Year != want.Year {
		if err := m.store.SetAlbumYear(ctx, t.AlbumID, want.Year); err != nil {
			return t, err
		}
		t.Year = want.Year
	}
	return t, nil
}

func (m *Manager) EditTags(ctx context.Context, id int64, patch TagPatch) (store.Track, error) {
	return m.edit(ctx, id, patch, nil)
}

// SetCover intègre une pochette au fichier d'un morceau.
func (m *Manager) SetCover(ctx context.Context, id int64, image []byte) (store.Track, error) {
	jpeg, err := media.ResizeImage(ctx, image, slices.Max(media.CoverSizes))
	if err != nil {
		return store.Track{}, err
	}
	return m.edit(ctx, id, TagPatch{}, jpeg)
}

// ---- Envoi ----

// Pending est un fichier en attente, avec les morceaux auxquels il ressemble.
type Pending struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Track      store.Track `json:"track"`
	HasCover   bool        `json:"hasCover"`
	Duplicates []Duplicate `json:"duplicates"`
}

type Duplicate struct {
	Track store.Track `json:"track"`
	Exact bool        `json:"exact"` // exactement le même son
}

// Receive enregistre un fichier envoyé et l'analyse. size vaut -1 si inconnue.
func (m *Manager) Receive(ctx context.Context, name string, size int64, body io.Reader) (Pending, error) {
	name = filepath.Base(filepath.Clean("/" + strings.ReplaceAll(strings.ToValidUTF8(name, "_"), `\`, "/")))
	if !media.Supported(name) {
		return Pending{}, ErrUnsupported
	}
	if size > MaxUpload {
		return Pending{}, ErrTooLarge
	}
	if err := m.checkPlugged(ctx); err != nil {
		return Pending{}, err
	}
	if err := m.checkSpace(max(size, 0)); err != nil {
		return Pending{}, err
	}
	tmp, err := m.createTemp(strings.ToLower(filepath.Ext(name)))
	if err != nil {
		return Pending{}, err
	}
	defer os.Remove(tmp.Name()) // sans effet une fois déplacé
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(body, MaxUpload+1))
	if err != nil {
		return Pending{}, err
	}
	if n > MaxUpload {
		return Pending{}, ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		return Pending{}, err
	}

	info, err := media.Probe(ctx, tmp.Name())
	if err != nil {
		return Pending{}, unreadable(ctx, name, err)
	}
	t := describe(name, info)
	t.Size = n
	if info.HasCover {
		t.Cover = store.CoverEmbedded
	}
	if t.AudioHash, err = media.Fingerprint(ctx, tmp.Name()); err != nil {
		return Pending{}, unreadable(ctx, name, err)
	}
	// Les morceaux de même durée sont peut-être ce fichier, avec d'autres tags.
	candidates, err := m.store.Unhashed(ctx, t)
	if err != nil {
		return Pending{}, err
	}
	for _, c := range candidates {
		hash, err := media.Fingerprint(ctx, filepath.Join(m.root, c.Path))
		if err != nil {
			slog.Warn("empreinte impossible", "fichier", c.Path, "erreur", err)
			continue
		}
		if err := m.store.SetAudioHash(ctx, c.ID, hash); err != nil && !errors.Is(err, store.ErrNotFound) {
			return Pending{}, err
		}
	}

	if err := os.MkdirAll(m.work("incoming"), 0o755); err != nil {
		return Pending{}, err
	}
	u := store.Upload{Name: name, File: filepath.Base(tmp.Name()), Track: t}
	path := m.work("incoming", u.File)
	if err := os.Rename(tmp.Name(), path); err != nil {
		return Pending{}, err
	}
	if u.ID, err = m.store.AddUpload(ctx, u); err != nil {
		os.Remove(path)
		if errors.Is(err, store.ErrConflict) {
			return Pending{}, ErrWaiting
		}
		return Pending{}, err
	}
	return m.pending(ctx, u)
}

// checkPlugged évite d'écrire dans le point de montage d'un disque débranché,
// donc sur la carte SD.
func (m *Manager) checkPlugged(ctx context.Context) error {
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return err
	}
	counts, err := m.store.Counts(ctx)
	if err == nil && len(entries) == 0 && counts.Tracks > 0 {
		return ErrUnplugged
	}
	return err
}

func unreadable(ctx context.Context, name string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	slog.Warn("envoi refusé", "fichier", name, "erreur", err)
	return ErrUnreadable
}

func (m *Manager) pending(ctx context.Context, u store.Upload) (Pending, error) {
	similar, err := m.store.SimilarTracks(ctx, u.Track)
	if err != nil {
		return Pending{}, err
	}
	p := Pending{ID: u.ID, Name: u.Name, Track: u.Track, HasCover: u.Track.Cover != "", Duplicates: []Duplicate{}}
	p.Track.Cover = ""
	for _, t := range similar {
		p.Duplicates = append(p.Duplicates, Duplicate{t, t.AudioHash == u.Track.AudioHash})
	}
	return p, nil
}

// Pending liste les fichiers en attente.
func (m *Manager) Pending(ctx context.Context) ([]Pending, error) {
	uploads, err := m.store.Uploads(ctx)
	if err != nil {
		return nil, err
	}
	list := []Pending{}
	for _, u := range uploads {
		p, err := m.pending(ctx, u)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, nil
}

// Discard abandonne un fichier en attente.
func (m *Manager) Discard(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, err := m.store.Upload(ctx, id)
	if err != nil {
		return err
	}
	if err := m.store.DeleteUpload(ctx, id); err != nil {
		return err
	}
	if err := os.Remove(m.work("incoming", u.File)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Import range un fichier en attente dans la bibliothèque. replace désigne le
// morceau dont il prend la place (0 pour aucun) ; l'ancien va à la corbeille.
func (m *Manager) Import(ctx context.Context, id int64, patch TagPatch, replace int64) (store.Track, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, err := m.store.Upload(ctx, id)
	if err != nil {
		return store.Track{}, err
	}
	var old store.Track
	if replace != 0 {
		if old, err = m.store.Track(ctx, replace); err != nil {
			return store.Track{}, err
		}
	}
	incoming := m.work("incoming", u.File)
	info, err := media.Probe(ctx, incoming)
	if err != nil {
		return store.Track{}, err
	}
	cur := describe(u.Name, info)
	want, err := patch.apply(cur)
	if err != nil {
		return store.Track{}, err
	}
	changes := tags.Changes{Text: diff(cur, want, info)}
	if info.Tags["title"] == "" {
		// Le titre vient du nom du fichier, qui va changer.
		changes.Text[tags.Title] = want.Title
	}
	if !changes.Empty() {
		if err := m.rewrite(ctx, incoming, u.Track.AudioHash, want, changes); err != nil {
			return store.Track{}, err
		}
	}

	// À partir d'ici on va au bout, même si le client part.
	ctx = context.WithoutCancel(ctx)
	restore := func() {}
	if replace != 0 {
		trashed, err := m.moveToTrash(old.Path)
		if err != nil {
			return store.Track{}, err
		}
		restore = func() {
			back := filepath.Join(m.root, old.Path)
			if err := errors.Join(os.MkdirAll(filepath.Dir(back), 0o755), os.Rename(trashed, back)); err != nil {
				slog.Error("retour depuis la corbeille", "fichier", old.Path, "erreur", err)
			}
		}
	}
	rel, err := m.place(incoming, trackPath(want, filepath.Ext(u.File)))
	if err != nil {
		restore()
		return store.Track{}, err
	}
	t, _, err := inspect(ctx, m.root, rel, folderCover(m.root, filepath.Dir(rel)))
	if err != nil {
		return t, err
	}
	t.AudioHash = u.Track.AudioHash
	if replace != 0 {
		if err := m.store.MoveTrack(ctx, replace, rel); err != nil {
			return t, err
		}
	}
	newID, err := m.store.SaveTrack(ctx, t)
	if err != nil {
		return t, err
	}
	if err := m.store.DeleteUpload(ctx, id); err != nil {
		return t, err
	}
	return m.store.Track(ctx, newID)
}

// trackPath donne l'emplacement d'un morceau : Artiste/Album/1-02 Titre.flac.
func trackPath(t store.Track, ext string) string {
	name := t.Title
	if t.TrackNo > 0 {
		name = fmt.Sprintf("%02d - %s", t.TrackNo, name)
		if t.DiscNo > 0 {
			name = fmt.Sprintf("%d-%s", t.DiscNo, name)
		}
	}
	return filepath.Join(safeName(t.AlbumArtist), safeName(t.Album), safeName(name)+ext)
}

// safeName rend un texte utilisable comme nom de fichier, y compris sur un
// disque au format Windows.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimLeft(s, ". ")
	for len(s) > 150 { // les systèmes de fichiers comptent en octets
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return cmp.Or(strings.TrimRight(s, ". "), "Sans nom")
}

// place déplace un fichier vers rel dans la bibliothèque, sans rien écraser, et
// renvoie l'emplacement obtenu.
func (m *Manager) place(from, rel string) (string, error) {
	ext := filepath.Ext(rel)
	base := strings.TrimSuffix(rel, ext)
	if err := os.MkdirAll(filepath.Join(m.root, filepath.Dir(rel)), 0o755); err != nil {
		return "", err
	}
	for i := 2; ; i++ {
		_, err := os.Lstat(filepath.Join(m.root, rel))
		if errors.Is(err, fs.ErrNotExist) {
			return rel, os.Rename(from, filepath.Join(m.root, rel))
		}
		if err != nil {
			return "", err
		}
		rel = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// ---- Corbeille ----

// Trashed est un fichier de la corbeille.
type Trashed struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deletedAt"`
}

var trashID = regexp.MustCompile(`^[0-9]{1,19}$`)

// moveToTrash garde le chemin d'origine sous un dossier portant la date.
func (m *Manager) moveToTrash(rel string) (string, error) {
	for id := time.Now().UnixMilli(); ; id++ {
		dir := m.work("trash", strconv.FormatInt(id, 10))
		if _, err := os.Lstat(dir); err == nil {
			continue
		}
		to := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return "", err
		}
		if err := os.Rename(filepath.Join(m.root, rel), to); err != nil {
			os.RemoveAll(dir) // ne contient que des dossiers vides
			return "", err
		}
		removeEmptyParents(m.root, filepath.Dir(rel))
		return to, nil
	}
}

// removeEmptyParents retire dir et ses parents tant qu'ils sont vides.
func removeEmptyParents(root, dir string) {
	for ; dir != "."; dir = filepath.Dir(dir) {
		if os.Remove(filepath.Join(root, dir)) != nil {
			return
		}
	}
}

// Trash met un morceau à la corbeille.
func (m *Manager) Trash(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.store.Track(ctx, id)
	if err != nil {
		return err
	}
	if _, err := m.moveToTrash(t.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return m.store.DeleteTrack(context.WithoutCancel(ctx), id)
}

func (m *Manager) TrashList() ([]Trashed, error) {
	list := []Trashed{}
	entries, err := os.ReadDir(m.work("trash"))
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range slices.Backward(entries) {
		if !trashID.MatchString(e.Name()) {
			continue
		}
		t, err := m.trashed(e.Name())
		if err != nil {
			return nil, err
		}
		if t.Path != "" {
			list = append(list, t)
		}
	}
	return list, nil
}

func (m *Manager) trashed(id string) (Trashed, error) {
	ms, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return Trashed{}, store.ErrNotFound
	}
	t := Trashed{ID: id, DeletedAt: time.UnixMilli(ms).UTC()}
	dir := m.work("trash", id)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		t.Size = info.Size()
		t.Path, err = filepath.Rel(dir, path)
		return cmp.Or(err, fs.SkipAll)
	})
	return t, err
}

// Restore remet un fichier de la corbeille à sa place.
func (m *Manager) Restore(ctx context.Context, id string) (store.Track, error) {
	if !trashID.MatchString(id) {
		return store.Track{}, store.ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	item, err := m.trashed(id)
	if errors.Is(err, fs.ErrNotExist) || err == nil && item.Path == "" {
		return store.Track{}, store.ErrNotFound
	}
	if err != nil {
		return store.Track{}, err
	}
	ctx = context.WithoutCancel(ctx)
	rel, err := m.place(m.work("trash", id, item.Path), item.Path)
	if err != nil {
		return store.Track{}, err
	}
	os.RemoveAll(m.work("trash", id)) // ne contient plus que des dossiers vides
	t, _, err := inspect(ctx, m.root, rel, folderCover(m.root, filepath.Dir(rel)))
	if err != nil {
		return t, err
	}
	newID, err := m.store.SaveTrack(ctx, t)
	if err != nil {
		return t, err
	}
	return m.store.Track(ctx, newID)
}

// EmptyTrash supprime définitivement le contenu de la corbeille.
func (m *Manager) EmptyTrash() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return os.RemoveAll(m.work("trash"))
}
