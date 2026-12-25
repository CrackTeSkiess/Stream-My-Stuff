package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Upload est un fichier reçu, en attente d'ajout à la bibliothèque.
type Upload struct {
	ID    int64
	Name  string // nom d'origine
	File  string // nom dans le dossier d'attente
	Track Track
}

func scanUpload(r *sql.Rows, u *Upload) error {
	var track string
	if err := r.Scan(&u.ID, &u.Name, &u.File, &track, &u.Track.AudioHash); err != nil {
		return err
	}
	return json.Unmarshal([]byte(track), &u.Track)
}

const uploadColumns = `SELECT id, name, file, track, audio_hash FROM uploads `

// AddUpload enregistre un fichier reçu. ErrConflict : le même est déjà en attente.
func (s *Store) AddUpload(ctx context.Context, u Upload) (int64, error) {
	track, err := json.Marshal(u.Track)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO uploads (name, file, track, audio_hash, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (audio_hash) DO NOTHING`,
		u.Name, u.File, string(track), u.Track.AudioHash, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		return 0, ErrConflict
	}
	return res.LastInsertId()
}

func (s *Store) Uploads(ctx context.Context) ([]Upload, error) {
	return collect(ctx, s.db, scanUpload, uploadColumns+`ORDER BY id`)
}

func (s *Store) Upload(ctx context.Context, id int64) (Upload, error) {
	list, err := collect(ctx, s.db, scanUpload, uploadColumns+`WHERE id = ?`, id)
	if err != nil {
		return Upload{}, err
	}
	if len(list) == 0 {
		return Upload{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) DeleteUpload(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM uploads WHERE id = ?`, id))
}
