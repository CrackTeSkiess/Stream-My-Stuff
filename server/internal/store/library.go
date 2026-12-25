package store

import (
	"context"
	"database/sql"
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
}

type Track struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	ArtistID   int64  `json:"artistId"`
	Artist     string `json:"artist"`
	AlbumID    int64  `json:"albumId"`
	Album      string `json:"album"`
	TrackNo    int    `json:"trackNo,omitempty"`
	DiscNo     int    `json:"discNo,omitempty"`
	Genre      string `json:"genre,omitempty"`
	Codec      string `json:"codec"`
	Bitrate    int    `json:"bitrate"` // en bits par seconde
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
	DurationMs int64  `json:"durationMs"`
	Size       int64  `json:"size"`

	Path    string `json:"-"` // relatif à la bibliothèque
	MtimeNs int64  `json:"-"`
	Missing bool   `json:"-"`
}

// ScannedTrack est un fichier analysé, prêt à être enregistré.
type ScannedTrack struct {
	Track
	AlbumArtist string
	Year        int
}

type KnownFile struct {
	Size, MtimeNs int64
	Missing       bool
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
	rows, err := s.db.QueryContext(ctx, `SELECT path, size, mtime_ns, missing FROM tracks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]KnownFile{}
	for rows.Next() {
		var path string
		var f KnownFile
		if err := rows.Scan(&path, &f.Size, &f.MtimeNs, &f.Missing); err != nil {
			return nil, err
		}
		known[path] = f
	}
	return known, rows.Err()
}

// SaveTrack ajoute un morceau ou met à jour celui qui a le même chemin, en
// gardant alors son identifiant.
func (s *Store) SaveTrack(ctx context.Context, t ScannedTrack) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		artistID, err := upsertArtist(ctx, tx, t.Artist)
		if err != nil {
			return err
		}
		albumArtistID, err := upsertArtist(ctx, tx, t.AlbumArtist)
		if err != nil {
			return err
		}
		var albumID, id int64
		err = tx.QueryRowContext(ctx,
			`INSERT INTO albums (artist_id, title, title_key, sort_key, year) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT (artist_id, title_key) DO UPDATE
			 SET year = CASE WHEN excluded.year > 0 THEN excluded.year ELSE year END
			 RETURNING id`,
			albumArtistID, t.Album, key(t.Album), sortKey(t.Album), t.Year).Scan(&albumID)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx,
			`INSERT INTO tracks (path, size, mtime_ns, title, sort_key, artist_id, album_id, track_no, disc_no,
			                     genre, codec, bitrate, sample_rate, channels, duration_ms, added_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (path) DO UPDATE SET
			   size = excluded.size, mtime_ns = excluded.mtime_ns, missing = 0, title = excluded.title,
			   sort_key = excluded.sort_key, artist_id = excluded.artist_id, album_id = excluded.album_id,
			   track_no = excluded.track_no, disc_no = excluded.disc_no, genre = excluded.genre,
			   codec = excluded.codec, bitrate = excluded.bitrate, sample_rate = excluded.sample_rate,
			   channels = excluded.channels, duration_ms = excluded.duration_ms
			 RETURNING id`,
			t.Path, t.Size, t.MtimeNs, t.Title, sortKey(t.Title), artistID, albumID, t.TrackNo, t.DiscNo,
			t.Genre, t.Codec, t.Bitrate, t.SampleRate, t.Channels, t.DurationMs, time.Now().Unix()).Scan(&id)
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
}

func upsertArtist(ctx context.Context, tx *sql.Tx, name string) (id int64, err error) {
	// Le DO UPDATE sans effet sert à obtenir l'identifiant existant.
	err = tx.QueryRowContext(ctx,
		`INSERT INTO artists (name, name_key, sort_key) VALUES (?, ?, ?)
		 ON CONFLICT (name_key) DO UPDATE SET name_key = excluded.name_key RETURNING id`,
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

const trackColumns = `SELECT t.id, t.title, t.artist_id, ar.name, t.album_id, al.title, t.track_no, t.disc_no,
	t.genre, t.codec, t.bitrate, t.sample_rate, t.channels, t.duration_ms, t.size, t.path, t.mtime_ns, t.missing
	FROM tracks t JOIN artists ar ON ar.id = t.artist_id JOIN albums al ON al.id = t.album_id `

const albumColumns = `SELECT al.id, al.title, al.artist_id, ar.name, al.year, count(*), sum(t.duration_ms)
	FROM albums al JOIN artists ar ON ar.id = al.artist_id JOIN tracks t ON t.album_id = al.id AND NOT t.missing `

const artistColumns = `SELECT * FROM (SELECT ar.id, ar.name,
	(SELECT count(DISTINCT al.id) FROM albums al JOIN tracks t ON t.album_id = al.id AND NOT t.missing
	 WHERE al.artist_id = ar.id) AS albums,
	(SELECT count(*) FROM tracks t WHERE t.artist_id = ar.id AND NOT t.missing) AS tracks,
	ar.sort_key AS sort_key
	FROM artists ar) ar WHERE (albums > 0 OR tracks > 0) `

func scanTrack(r *sql.Rows, t *Track) error {
	return r.Scan(&t.ID, &t.Title, &t.ArtistID, &t.Artist, &t.AlbumID, &t.Album, &t.TrackNo, &t.DiscNo,
		&t.Genre, &t.Codec, &t.Bitrate, &t.SampleRate, &t.Channels, &t.DurationMs, &t.Size, &t.Path, &t.MtimeNs, &t.Missing)
}

func scanAlbum(r *sql.Rows, a *Album) error {
	return r.Scan(&a.ID, &a.Title, &a.ArtistID, &a.Artist, &a.Year, &a.Tracks, &a.DurationMs)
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
		`WHERE t.album_id = ? AND NOT t.missing ORDER BY t.disc_no, t.track_no, t.sort_key, t.id`, id)
	return albums[0], tracks, err
}

// Tracks liste les morceaux, éventuellement d'un seul artiste (0 pour tous).
func (s *Store) Tracks(ctx context.Context, artistID int64, p Page) ([]Track, error) {
	return collect(ctx, s.db, scanTrack, trackColumns+
		`WHERE NOT t.missing AND ? IN (0, t.artist_id) ORDER BY t.sort_key, t.id LIMIT ? OFFSET ?`,
		artistID, p.Limit, p.Offset)
}

func (s *Store) Track(ctx context.Context, id int64) (Track, error) {
	tracks, err := collect(ctx, s.db, scanTrack, trackColumns+`WHERE t.id = ? AND NOT t.missing`, id)
	if err != nil {
		return Track{}, err
	}
	if len(tracks) == 0 {
		return Track{}, ErrNotFound
	}
	return tracks[0], nil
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
