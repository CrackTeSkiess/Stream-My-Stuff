package library

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
)

const (
	unknownArtist  = "Artiste inconnu"
	unknownAlbum   = "Album inconnu"
	variousArtists = "Artistes divers"
)

// inspect lit un fichier de root et décrit le morceau qu'il contient.
// folderCover est l'image de son dossier, utilisée s'il n'a pas de pochette.
func inspect(ctx context.Context, root, rel, folderCover string) (store.Track, media.Info, error) {
	path := filepath.Join(root, rel)
	st, err := os.Stat(path)
	if err != nil {
		return store.Track{}, media.Info{}, err
	}
	info, err := media.Probe(ctx, path)
	if err != nil {
		return store.Track{}, media.Info{}, err
	}
	t := describe(filepath.Base(rel), info)
	t.Path, t.Size, t.MtimeNs = rel, st.Size(), st.ModTime().UnixNano()
	if t.CoverSource = folderCover; info.HasCover {
		t.CoverSource = store.CoverEmbedded
	}
	return t, info, nil
}

// describe complète les tags manquants avec des valeurs lisibles.
func describe(name string, info media.Info) store.Track {
	tag := func(fallback string, names ...string) string {
		for _, n := range names {
			if v := info.Tags[n]; v != "" {
				return v
			}
		}
		return fallback
	}
	artist := tag(unknownArtist, "artist")
	albumArtist := artist
	if tag("", "compilation", "tcmp") == "1" {
		albumArtist = variousArtists
	}
	return store.Track{
		Title:       tag(strings.TrimSuffix(name, filepath.Ext(name)), "title"),
		Artist:      artist,
		Album:       tag(unknownAlbum, "album"),
		AlbumArtist: tag(albumArtist, albumArtistTags...),
		TrackNo:     leadingInt(tag("", "track", "tracknumber")),
		DiscNo:      leadingInt(tag("", "disc", "discnumber")),
		Year:        leadingInt(tag("", "date", "year", "originaldate")),
		Genre:       tag("", "genre"),
		Codec:       info.Codec,
		Bitrate:     info.Bitrate,
		SampleRate:  info.SampleRate,
		Channels:    info.Channels,
		DurationMs:  info.Duration.Milliseconds(),
	}
}

var albumArtistTags = []string{"album_artist", "albumartist", "album artist"}

func hasAlbumArtist(info media.Info) bool {
	return slices.ContainsFunc(albumArtistTags, func(n string) bool { return info.Tags[n] != "" })
}

// coverNames liste les images de dossier reconnues, de la moins à la plus sûre.
var coverNames = []string{"album", "front", "folder", "cover"}

// coverRank vaut 0 si le fichier n'est pas une image de dossier.
func coverRank(path string) int {
	name := strings.ToLower(filepath.Base(path))
	ext := filepath.Ext(name)
	if !slices.Contains([]string{".jpg", ".jpeg", ".png", ".webp"}, ext) {
		return 0
	}
	return slices.Index(coverNames, strings.TrimSuffix(name, ext)) + 1
}

// folderCover cherche l'image du dossier dir, relatif à root.
func folderCover(root, dir string) string {
	entries, _ := os.ReadDir(filepath.Join(root, dir))
	best, rank := "", 0
	for _, e := range entries {
		if r := coverRank(e.Name()); r > rank && e.Type().IsRegular() {
			if info, err := e.Info(); err == nil {
				best, rank = store.FolderCover(filepath.Join(dir, e.Name()), info.ModTime().UnixNano()), r
			}
		}
	}
	return best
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
