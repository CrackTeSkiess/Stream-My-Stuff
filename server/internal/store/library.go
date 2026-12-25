package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
)

type Artist struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Albums int    `json:"albums"`
	Tracks int    `json:"tracks"`
}

type Album struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	ArtistID   int64  `json:"artistId"`
	Artist     string `json:"artist"`
	Year       int    `json:"year,omitempty"`
	Tracks     int    `json:"tracks"`
	DurationMs int64  `json:"durationMs"`
	Cover      string `json:"cover,omitempty"` // change avec l'image, vide sans pochette
}

type Track struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	ArtistID    int64  `json:"artistId"`
	Artist      string `json:"artist"`
	AlbumID     int64  `json:"albumId"`
	Album       string `json:"album"`
	AlbumArtist string `json:"albumArtist"`
	Year        int    `json:"year,omitempty"`
	TrackNo     int    `json:"trackNo,omitempty"`
	DiscNo      int    `json:"discNo,omitempty"`
	Genre       string `json:"genre,omitempty"`
	Codec       string `json:"codec"`
	Bitrate     int    `json:"bitrate"` // en bits par seconde
	SampleRate  int    `json:"sampleRate"`
	Channels    int    `json:"channels"`
	DurationMs  int64  `json:"durationMs"`
	Size        int64  `json:"size"`
	Cover       string `json:"cover,omitempty"` // celle de l'album

	Path        string `json:"-"` // relatif à la bibliothèque
	MtimeNs     int64  `json:"-"`
	Missing     bool   `json:"-"`
	CoverSource string `json:"-"` // CoverEmbedded, une image du dossier (FolderCover) ou vide
	AudioHash   string `json:"-"` // vide tant qu'elle n'a pas été calculée
}

// CoverEmbedded signale une pochette intégrée au fichier audio.
const CoverEmbedded = "embedded"

// FolderCover décrit une image du dossier. Sa date en fait partie, pour voir
// quand elle est remplacée.
func FolderCover(path string, mtimeNs int64) string { return fmt.Sprintf("%d:%s", mtimeNs, path) }

// FolderCoverPath retrouve le chemin donné à FolderCover.
func FolderCoverPath(source string) string {
	_, path, _ := strings.Cut(source, ":")
	return path
}

type KnownFile struct {
	Size, MtimeNs int64
	Missing       bool
	CoverSource   string
}

type Page struct{ Limit, Offset int }

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func collect[T any](ctx context.Context, q querier, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{} // jamais nil, pour donner [] en JSON
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---- Analyse ----

func (s *Store) KnownFiles(ctx context.Context) (map[string]KnownFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, size, mtime_ns, missing, cover FROM tracks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]KnownFile{}
	for rows.Next() {
		var path string
		var f KnownFile
		if err := rows.Scan(&path, &f.Size, &f.MtimeNs, &f.Missing, &f.CoverSource); err != nil {
			return nil, err
		}
		known[path] = f
	}
	return known, rows.Err()
}

// SaveTrack ajoute un morceau ou met à jour celui qui a le même chemin, en
// gardant alors son identifiant.
func (s *Store) SaveTrack(ctx context.Context, t Track) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		artistID, err := upsertArtist(ctx, tx, t.Artist)
		if err != nil {
			return err
		}
		albumArtistID, err := upsertArtist(ctx, tx, t.AlbumArtist)
		if err != nil {
			return err
		}
		var albumID int64
		err = tx.QueryRowContext(ctx,
			`INSERT INTO albums (artist_id, title, title_key, sort_key, year) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT (artist_id, title_key) DO UPDATE
			 SET title = excluded.title, sort_key = excluded.sort_key,
			     year = CASE WHEN excluded.year > 0 THEN excluded.year ELSE year END
			 RETURNING id`,
			albumArtistID, t.Album, key(t.Album), sortKey(t.Album), t.Year).Scan(&albumID)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx,
			`INSERT INTO tracks (path, size, mtime_ns, title, sort_key, artist_id, album_id, track_no, disc_no,
			                     genre, codec, bitrate, sample_rate, channels, duration_ms, cover, audio_hash, added_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (path) DO UPDATE SET
			   size = excluded.size, mtime_ns = excluded.mtime_ns, missing = 0, title = excluded.title,
			   sort_key = excluded.sort_key, artist_id = excluded.artist_id, album_id = excluded.album_id,
			   track_no = excluded.track_no, disc_no = excluded.disc_no, genre = excluded.genre,
			   codec = excluded.codec, bitrate = excluded.bitrate, sample_rate = excluded.sample_rate,
			   channels = excluded.channels, duration_ms = excluded.duration_ms,
			   cover = excluded.cover, audio_hash = excluded.audio_hash
			 RETURNING id`,
			t.Path, t.Size, t.MtimeNs, t.Title, sortKey(t.Title), artistID, albumID, t.TrackNo, t.DiscNo,
			t.Genre, t.Codec, t.Bitrate, t.SampleRate, t.Channels, t.DurationMs, t.CoverSource, t.AudioHash,
			time.Now().Unix()).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tracks_fts WHERE rowid = ?`, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO tracks_fts (rowid, title, artist, album, album_artist) VALUES (?, ?, ?, ?, ?)`,
			id, t.Title, t.Artist, t.Album, t.AlbumArtist)
		return err
	})
	return id, err
}

// MoveTrack rattache un morceau à un autre fichier, en gardant son identifiant.
func (s *Store) MoveTrack(ctx context.Context, id int64, path string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := deleteTracks(ctx, tx, `path = ? AND id <> ?`, path, id); err != nil {
			return err
		}
		return affected(tx.ExecContext(ctx, `UPDATE tracks SET path = ? WHERE id = ?`, path, id))
	})
}

func (s *Store) DeleteTrack(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return deleteTracks(ctx, tx, `id = ?`, id) })
}

func deleteTracks(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM tracks_fts WHERE rowid IN (SELECT id FROM tracks WHERE `+where+`)`, args...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM tracks WHERE `+where, args...)
	return err
}

// SetCovers change la source de la pochette de morceaux, désignés par chemin.
func (s *Store) SetCovers(ctx context.Context, sources map[string]string) error {
	if len(sources) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for path, source := range sources {
			if _, err := tx.ExecContext(ctx, `UPDATE tracks SET cover = ? WHERE path = ?`, source, path); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetAlbumYear fixe l'année d'un album, 0 pour l'effacer. SaveTrack ne l'efface
// jamais : un seul morceau sans année ne doit pas la retirer à tout l'album.
func (s *Store) SetAlbumYear(ctx context.Context, id int64, year int) error {
	return affected(s.db.ExecContext(ctx, `UPDATE albums SET year = ? WHERE id = ?`, year, id))
}

func (s *Store) SetAudioHash(ctx context.Context, id int64, hash string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE tracks SET audio_hash = ? WHERE id = ?`, hash, id))
}

func upsertArtist(ctx context.Context, tx *sql.Tx, name string) (id int64, err error) {
	// L'écriture la plus récente du nom l'emporte (majuscules, accents).
	err = tx.QueryRowContext(ctx,
		`INSERT INTO artists (name, name_key, sort_key) VALUES (?, ?, ?)
		 ON CONFLICT (name_key) DO UPDATE SET name = excluded.name, sort_key = excluded.sort_key RETURNING id`,
		name, key(name), sortKey(name)).Scan(&id)
	return id, err
}

// SetMissing marque des morceaux comme absents du disque, ou de nouveau
// présents. Ils ne sont pas supprimés : un disque débranché ne doit pas faire
// perdre ce qui leur est rattaché.
func (s *Store) SetMissing(ctx context.Context, paths []string, missing bool) error {
	if len(paths) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `UPDATE tracks SET missing = ? WHERE path = ?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, p := range paths {
			if _, err := stmt.ExecContext(ctx, missing, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// Prune retire les albums et artistes auxquels plus aucun morceau n'est lié.
func (s *Store) Prune(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM albums WHERE id NOT IN (SELECT album_id FROM tracks)`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`DELETE FROM artists WHERE id NOT IN (SELECT artist_id FROM tracks)
			                       AND id NOT IN (SELECT artist_id FROM albums)`)
		return err
	})
}

// ---- Consultation ----

// albumCover décrit la pochette d'un album : celle de son premier morceau qui en a une.
const albumCover = `coalesce((SELECT c.id || '/' || c.mtime_ns || '/' || c.cover FROM tracks c
	WHERE c.album_id = al.id AND NOT c.missing AND c.cover <> '' ORDER BY max(c.disc_no, 1), c.track_no, c.id LIMIT 1), '')`

const trackColumns = `SELECT t.id, t.title, t.artist_id, ar.name, t.album_id, al.title, aa.name, al.year,
	t.track_no, t.disc_no, t.genre, t.codec, t.bitrate, t.sample_rate, t.channels, t.duration_ms, t.size,
	t.path, t.mtime_ns, t.missing, t.cover, t.audio_hash, ` + albumCover + `
	FROM tracks t JOIN artists ar ON ar.id = t.artist_id JOIN albums al ON al.id = t.album_id
	JOIN artists aa ON aa.id = al.artist_id `

const albumColumns = `SELECT al.id, al.title, al.artist_id, ar.name, al.year, count(*), sum(t.duration_ms), ` + albumCover + `
	FROM albums al JOIN artists ar ON ar.id = al.artist_id JOIN tracks t ON t.album_id = al.id AND NOT t.missing `

const artistColumns = `SELECT * FROM (SELECT ar.id, ar.name,
	(SELECT count(DISTINCT al.id) FROM albums al JOIN tracks t ON t.album_id = al.id AND NOT t.missing
	 WHERE al.artist_id = ar.id) AS albums,
	(SELECT count(*) FROM tracks t WHERE t.artist_id = ar.id AND NOT t.missing) AS tracks,
	ar.sort_key AS sort_key
	FROM artists ar) ar WHERE (albums > 0 OR tracks > 0) `

func scanTrack(r *sql.Rows, t *Track) error {
	err := r.Scan(&t.ID, &t.Title, &t.ArtistID, &t.Artist, &t.AlbumID, &t.Album, &t.AlbumArtist, &t.Year,
		&t.TrackNo, &t.DiscNo, &t.Genre, &t.Codec, &t.Bitrate, &t.SampleRate, &t.Channels, &t.DurationMs, &t.Size,
		&t.Path, &t.MtimeNs, &t.Missing, &t.CoverSource, &t.AudioHash, &t.Cover)
	t.Cover = coverVersion(t.Cover)
	return err
}

// coverVersion résume la description d'une pochette, pour l'API et les caches.
func coverVersion(description string) string {
	if description == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(description))
	return hex.EncodeToString(sum[:8])
}

func scanAlbum(r *sql.Rows, a *Album) error {
	err := r.Scan(&a.ID, &a.Title, &a.ArtistID, &a.Artist, &a.Year, &a.Tracks, &a.DurationMs, &a.Cover)
	a.Cover = coverVersion(a.Cover)
	return err
}

func scanArtist(r *sql.Rows, a *Artist) error {
	var sort string
	return r.Scan(&a.ID, &a.Name, &a.Albums, &a.Tracks, &sort)
}

func (s *Store) Artists(ctx context.Context, p Page) ([]Artist, error) {
	return collect(ctx, s.db, scanArtist, artistColumns+`ORDER BY sort_key, id LIMIT ? OFFSET ?`, p.Limit, p.Offset)
}

func (s *Store) Artist(ctx context.Context, id int64) (Artist, error) {
	artists, err := collect(ctx, s.db, scanArtist, artistColumns+`AND id = ?`, id)
	if err != nil {
		return Artist{}, err
	}
	if len(artists) == 0 {
		return Artist{}, ErrNotFound
	}
	return artists[0], nil
}

// Albums liste les albums, éventuellement d'un seul artiste (0 pour tous).
func (s *Store) Albums(ctx context.Context, artistID int64, p Page) ([]Album, error) {
	return collect(ctx, s.db, scanAlbum, albumColumns+
		`WHERE ? IN (0, al.artist_id) GROUP BY al.id ORDER BY al.sort_key, al.id LIMIT ? OFFSET ?`,
		artistID, p.Limit, p.Offset)
}

func (s *Store) Album(ctx context.Context, id int64) (Album, []Track, error) {
	albums, err := collect(ctx, s.db, scanAlbum, albumColumns+`WHERE al.id = ? GROUP BY al.id`, id)
	if err != nil {
		return Album{}, nil, err
	}
	if len(albums) == 0 {
		return Album{}, nil, ErrNotFound
	}
	tracks, err := collect(ctx, s.db, scanTrack, trackColumns+
		`WHERE t.album_id = ? AND NOT t.missing ORDER BY max(t.disc_no, 1), t.track_no, t.sort_key, t.id`, id)
	return albums[0], tracks, err
}

// Tracks liste les morceaux, éventuellement d'un seul artiste (0 pour tous).
func (s *Store) Tracks(ctx context.Context, artistID int64, p Page) ([]Track, error) {
	return collect(ctx, s.db, scanTrack, trackColumns+
		`WHERE NOT t.missing AND ? IN (0, t.artist_id) ORDER BY t.sort_key, t.id LIMIT ? OFFSET ?`,
		artistID, p.Limit, p.Offset)
}

func (s *Store) Track(ctx context.Context, id int64) (Track, error) {
	return s.oneTrack(ctx, `WHERE t.id = ? AND NOT t.missing`, id)
}

func (s *Store) oneTrack(ctx context.Context, where string, args ...any) (Track, error) {
	tracks, err := collect(ctx, s.db, scanTrack, trackColumns+where, args...)
	if err != nil {
		return Track{}, err
	}
	if len(tracks) == 0 {
		return Track{}, ErrNotFound
	}
	return tracks[0], nil
}

// CoverTrack donne le morceau dont vient la pochette d'un album.
func (s *Store) CoverTrack(ctx context.Context, albumID int64) (Track, error) {
	return s.oneTrack(ctx, `WHERE t.album_id = ? AND NOT t.missing AND t.cover <> ''
		ORDER BY max(t.disc_no, 1), t.track_no, t.id LIMIT 1`, albumID)
}

// SimilarTracks cherche les morceaux qui ressemblent à t : ceux de même
// empreinte, et ceux de mêmes artiste et titre dont la durée est proche.
func (s *Store) SimilarTracks(ctx context.Context, t Track) ([]Track, error) {
	return collect(ctx, s.db, scanTrack, trackColumns+`WHERE NOT t.missing AND (
		(t.audio_hash <> '' AND t.audio_hash = ?)
		OR (ar.name_key = ? AND t.sort_key = ? AND abs(t.duration_ms - ?) <= 3000))
		ORDER BY t.audio_hash = ? DESC, t.id LIMIT 5`,
		t.AudioHash, key(t.Artist), sortKey(t.Title), t.DurationMs, t.AudioHash)
}

// Unhashed liste les morceaux sans empreinte qui pourraient avoir celle de t.
func (s *Store) Unhashed(ctx context.Context, t Track) ([]Track, error) {
	return collect(ctx, s.db, scanTrack, trackColumns+
		`WHERE NOT t.missing AND t.audio_hash = '' AND t.codec = ? AND abs(t.duration_ms - ?) <= 50`, t.Codec, t.DurationMs)
}

type LibraryCounts struct {
	Artists int `json:"artists"`
	Albums  int `json:"albums"`
	Tracks  int `json:"tracks"`
	Missing int `json:"missing"`
}

func (s *Store) Counts(ctx context.Context) (c LibraryCounts, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(DISTINCT artist_id), count(DISTINCT album_id), count(*),
		(SELECT count(*) FROM tracks WHERE missing) FROM tracks WHERE NOT missing`).
		Scan(&c.Artists, &c.Albums, &c.Tracks, &c.Missing)
	return c, err
}

type SearchResult struct {
	Artists []Artist `json:"artists"`
	Albums  []Album  `json:"albums"`
	Tracks  []Track  `json:"tracks"`
}

// Search cherche les mots de text, chacun pouvant être le début d'un mot.
func (s *Store) Search(ctx context.Context, text string, limit int) (SearchResult, error) {
	res := SearchResult{Artists: []Artist{}, Albums: []Album{}, Tracks: []Track{}}
	match := ftsQuery(text)
	if match == "" {
		return res, nil
	}
	var err error
	if res.Artists, err = collect(ctx, s.db, scanArtist, artistColumns+`AND id IN (
		SELECT artist_id FROM tracks WHERE id IN (SELECT rowid FROM tracks_fts WHERE tracks_fts MATCH ?)
		UNION
		SELECT artist_id FROM albums WHERE id IN (SELECT album_id FROM tracks
			WHERE id IN (SELECT rowid FROM tracks_fts WHERE tracks_fts MATCH ?))
		) ORDER BY sort_key, id LIMIT ?`, "artist : ("+match+")", "album_artist : ("+match+")", limit); err != nil {
		return res, err
	}
	if res.Albums, err = collect(ctx, s.db, scanAlbum, albumColumns+`WHERE al.id IN (
		SELECT album_id FROM tracks WHERE id IN (SELECT rowid FROM tracks_fts WHERE tracks_fts MATCH ?)
		) GROUP BY al.id ORDER BY al.sort_key, al.id LIMIT ?`, "{album album_artist} : ("+match+")", limit); err != nil {
		return res, err
	}
	res.Tracks, err = collect(ctx, s.db, scanTrack, trackColumns+
		`JOIN tracks_fts f ON f.rowid = t.id WHERE tracks_fts MATCH ? AND NOT t.missing
		 ORDER BY bm25(tracks_fts, 10, 5, 3, 2), t.id LIMIT ?`, match, limit)
	return res, err
}

func ftsQuery(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r)
	})
	if len(words) > 10 {
		words = words[:10]
	}
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " AND ")
}
