package store

// migrations contient les évolutions du schéma, dans l'ordre. On n'en modifie
// jamais une déjà publiée : on en ajoute une nouvelle à la fin.
var migrations = []string{`
CREATE TABLE users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	name          TEXT NOT NULL,
	name_key      TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	is_admin      INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL
);

CREATE TABLE sessions (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	token_hash   BLOB NOT NULL UNIQUE,
	device       TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE artists (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	name     TEXT NOT NULL,
	name_key TEXT NOT NULL UNIQUE,
	sort_key TEXT NOT NULL
);

CREATE TABLE albums (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	artist_id INTEGER NOT NULL REFERENCES artists(id),
	title     TEXT NOT NULL,
	title_key TEXT NOT NULL,
	sort_key  TEXT NOT NULL,
	year      INTEGER NOT NULL DEFAULT 0,
	UNIQUE (artist_id, title_key)
);

CREATE TABLE tracks (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	path        TEXT NOT NULL UNIQUE,
	size        INTEGER NOT NULL,
	mtime_ns    INTEGER NOT NULL,
	missing     INTEGER NOT NULL DEFAULT 0,
	title       TEXT NOT NULL,
	sort_key    TEXT NOT NULL,
	artist_id   INTEGER NOT NULL REFERENCES artists(id),
	album_id    INTEGER NOT NULL REFERENCES albums(id),
	track_no    INTEGER NOT NULL DEFAULT 0,
	disc_no     INTEGER NOT NULL DEFAULT 0,
	genre       TEXT NOT NULL DEFAULT '',
	codec       TEXT NOT NULL,
	bitrate     INTEGER NOT NULL,
	sample_rate INTEGER NOT NULL,
	channels    INTEGER NOT NULL,
	duration_ms INTEGER NOT NULL,
	added_at    INTEGER NOT NULL
);
CREATE INDEX tracks_album ON tracks(album_id);
CREATE INDEX tracks_artist ON tracks(artist_id);

CREATE VIRTUAL TABLE tracks_fts USING fts5(
	title, artist, album, album_artist,
	tokenize = "unicode61 remove_diacritics 2"
);
`, `
ALTER TABLE tracks ADD COLUMN cover TEXT NOT NULL DEFAULT '';
ALTER TABLE tracks ADD COLUMN audio_hash TEXT NOT NULL DEFAULT '';
-- Fait relire tous les fichiers à la prochaine analyse, pour trouver leur pochette.
UPDATE tracks SET mtime_ns = 0;

CREATE TABLE uploads (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	track      TEXT NOT NULL, -- morceau analysé, en JSON
	file       TEXT NOT NULL,
	audio_hash TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
);
`}
