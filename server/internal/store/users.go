package store

import (
	"context"
	"database/sql"
	"time"
)

type User struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"isAdmin"`
}

type Session struct {
	ID         int64     `json:"id"`
	Device     string    `json:"device"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Current    bool      `json:"current"`
}

func (s *Store) CreateUser(ctx context.Context, name, passwordHash string, admin bool) (User, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users (name, name_key, password_hash, is_admin, created_at)
		 VALUES (?, ?, ?, ?, ?) ON CONFLICT (name_key) DO NOTHING`,
		name, key(name), passwordHash, admin, time.Now().Unix())
	if err != nil {
		return User{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, err
	} else if n == 0 {
		return User{}, ErrConflict
	}
	id, err := res.LastInsertId()
	return User{ID: id, Name: name, IsAdmin: admin}, err
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	return collect(ctx, s.db, func(r *sql.Rows, u *User) error {
		return r.Scan(&u.ID, &u.Name, &u.IsAdmin)
	}, `SELECT id, name, is_admin FROM users ORDER BY name_key`)
}

// Credentials renvoie un compte et le hachage de son mot de passe.
func (s *Store) Credentials(ctx context.Context, name string) (u User, hash string, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT id, name, is_admin, password_hash FROM users WHERE name_key = ?`, key(name)).
		Scan(&u.ID, &u.Name, &u.IsAdmin, &hash)
	return u, hash, notFound(err)
}

// SetPassword change le mot de passe et ferme les sessions du compte, sauf
// keepSession (0 pour toutes les fermer).
func (s *Store) SetPassword(ctx context.Context, userID int64, passwordHash string, keepSession int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.ExecContext(ctx,
			`UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`DELETE FROM sessions WHERE user_id = ? AND id <> ?`, userID, keepSession)
		return err
	})
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)); err != nil {
			return err
		}
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin`).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return ErrLastAdmin
		}
		return nil
	})
}

func (s *Store) CreateSession(ctx context.Context, userID int64, tokenHash []byte, device string) error {
	now := time.Now().Unix()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (user_id, token_hash, device, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?)`,
		userID, tokenHash, device, now, now)
	return err
}

// UseSession retrouve le compte lié à un jeton et note l'utilisation de la
// session. Une session inutilisée depuis plus de maxIdle est refusée.
func (s *Store) UseSession(ctx context.Context, tokenHash []byte, maxIdle time.Duration) (u User, sessionID int64, err error) {
	var lastSeen int64
	now := time.Now()
	err = s.db.QueryRowContext(ctx,
		`SELECT s.id, s.last_seen_at, u.id, u.name, u.is_admin
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.last_seen_at > ?`, tokenHash, now.Add(-maxIdle).Unix()).
		Scan(&sessionID, &lastSeen, &u.ID, &u.Name, &u.IsAdmin)
	if err != nil {
		return User{}, 0, notFound(err)
	}
	// Une écriture par heure au plus, pour ménager le disque.
	if now.Unix()-lastSeen > 3600 {
		_, err = s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, now.Unix(), sessionID)
	}
	return u, sessionID, err
}

func (s *Store) Sessions(ctx context.Context, userID int64) ([]Session, error) {
	return collect(ctx, s.db, func(r *sql.Rows, v *Session) error {
		var created, seen int64
		err := r.Scan(&v.ID, &v.Device, &created, &seen)
		v.CreatedAt, v.LastSeenAt = time.Unix(created, 0).UTC(), time.Unix(seen, 0).UTC()
		return err
	}, `SELECT id, device, created_at, last_seen_at FROM sessions WHERE user_id = ? ORDER BY last_seen_at DESC, id DESC`, userID)
}

func (s *Store) DeleteSession(ctx context.Context, userID, id int64) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ? AND user_id = ?`, id, userID))
}

func (s *Store) DeleteIdleSessions(ctx context.Context, maxIdle time.Duration) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE last_seen_at <= ?`, time.Now().Add(-maxIdle).Unix())
	return err
}
