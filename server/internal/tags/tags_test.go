package tags_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/tags"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/testaudio"
)

func cover(t *testing.T, width int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, width))
	img.Set(1, 1, color.White)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// rewrite applique c à path et vérifie que le son n'a pas changé.
func rewrite(t *testing.T, path string, c tags.Changes) media.Info {
	t.Helper()
	before, err := media.Fingerprint(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := tags.Rewrite(&out, bytes.NewReader(src), filepath.Ext(path)[1:], c); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, out.Bytes(), 0o644)
	after, err := media.Fingerprint(t.Context(), path)
	if err != nil || after != before {
		t.Fatalf("le son a changé : %v", err)
	}
	info, err := media.Probe(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func expect(t *testing.T, info media.Info, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if info.Tags[k] != v {
			t.Errorf("%s : %q au lieu de %q", k, info.Tags[k], v)
		}
	}
}

func TestRewrite(t *testing.T) {
	dir := t.TempDir()
	for name, args := range map[string][]string{
		"a.flac": nil,
		"v3.mp3": {"-id3v2_version", "3"},
		"v4.mp3": {"-id3v2_version", "4"},
		"nu.mp3": {"-id3v2_version", "0", "-write_xing", "0"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			testaudio.Make(t, path, 2, map[string]string{
				"title": "Ancien", "artist": "Zoé", "album": "Al", "track": "3/12", "date": "1998-05-20", "genre": "Rock", "composer": "Léo",
			}, args...)
			info := rewrite(t, path, tags.Changes{
				Text: map[tags.Field]string{
					tags.Title: "Été 🎵 日本", tags.AlbumArtist: "Divers", tags.TrackNo: "4", tags.DiscNo: "2", tags.Year: "2001", tags.Genre: "",
				},
				Cover: cover(t, 40),
			})
			want := map[string]string{
				"title": "Été 🎵 日本", "album_artist": "Divers", "track": "4", "disc": "2", "date": "2001", "genre": "",
			}
			if name != "nu.mp3" {
				want["artist"], want["album"], want["composer"] = "Zoé", "Al", "Léo" // intacts
			}
			expect(t, info, want)
			if !info.HasCover {
				t.Error("pochette absente")
			}
			// La seconde pochette remplace la première au lieu de s'y ajouter.
			small, _ := os.Stat(path)
			rewrite(t, path, tags.Changes{Cover: cover(t, 40)})
			if again, _ := os.Stat(path); again.Size() != small.Size() {
				t.Errorf("le fichier passe de %d à %d octets", small.Size(), again.Size())
			}
		})
	}
}

// withTag met un tag ID3 fait à la main devant un MP3 sans tag.
func withTag(t *testing.T, version, flags byte, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.mp3")
	testaudio.Make(t, path, 1, nil, "-id3v2_version", "0", "-write_xing", "0")
	audio, _ := os.ReadFile(path)
	n := len(body)
	head := []byte{'I', 'D', '3', version, 0, flags, byte(n >> 21), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	os.WriteFile(path, slices.Concat(head, body, audio), 0o644)
	return path
}

func TestOldID3(t *testing.T) {
	edit := tags.Changes{Text: map[tags.Field]string{tags.Album: "Nouveau"}}

	t.Run("v2.2", func(t *testing.T) {
		pic := slices.Concat([]byte("\x00JPG\x03\x00"), cover(t, 16))
		body := slices.Concat([]byte("TT2\x00\x00\x05\x00Titi"), []byte("TAL\x00\x00\x04\x00Old"),
			[]byte{'P', 'I', 'C', byte(len(pic) >> 16), byte(len(pic) >> 8), byte(len(pic))}, pic, make([]byte, 20))
		info := rewrite(t, withTag(t, 2, 0, body), edit)
		expect(t, info, map[string]string{"title": "Titi", "album": "Nouveau"})
		if !info.HasCover {
			t.Error("pochette perdue")
		}
	})
	t.Run("v2.3 désynchronisé avec en-tête étendu", func(t *testing.T) {
		text := []byte("\x01\xff\xfeA\x00b\x00")
		frame := slices.Concat([]byte("TIT2"), binary.BigEndian.AppendUint32(nil, uint32(len(text))), []byte{0, 0}, text)
		body := slices.Concat([]byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0}, frame)
		body = bytes.ReplaceAll(body, []byte{0xff, 0xfe}, []byte{0xff, 0, 0xfe})
		expect(t, rewrite(t, withTag(t, 3, 0xc0, body), edit), map[string]string{"title": "Ab", "album": "Nouveau"})
	})
	t.Run("v2.4 avec tailles à l'ancienne", func(t *testing.T) {
		long := bytes.Repeat([]byte("x"), 200)
		frame := slices.Concat([]byte("TIT2\x00\x00\x00\xc9\x00\x00\x03"), long, []byte("TPE1\x00\x00\x00\x03\x00\x00\x03Zo"))
		expect(t, rewrite(t, withTag(t, 4, 0, frame), edit), map[string]string{"title": string(long), "artist": "Zo", "album": "Nouveau"})
	})
}

func TestDamaged(t *testing.T) {
	for name, data := range map[string]string{
		"flac": "fLaC\x00\x00\x00\x22trop court",
		"mp3":  "ID3\x03\x00\x00\x00\x00\x00\x14TIT2\x00\x00\xff\xff\x00\x00\x00abcdefghi",
	} {
		c := tags.Changes{Text: map[tags.Field]string{tags.Title: "x"}}
		if err := tags.Rewrite(&bytes.Buffer{}, bytes.NewReader([]byte(data)), name, c); err != tags.ErrDamaged {
			t.Errorf("%s : %v", name, err)
		}
	}
}
