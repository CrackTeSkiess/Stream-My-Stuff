package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/testaudio"
)

func TestNeedsTranscode(t *testing.T) {
	for _, tc := range []struct {
		q       Quality
		bitrate int
		want    bool
	}{
		{Original, 1_000_000, false},
		{192, 1_000_000, true}, // FLAC
		{128, 320_000, true},   // MP3 320
		{192, 128_000, false},  // déjà plus léger
		{192, 190_000, false},  // VBR
		{192, 195_000, false},  // à peine au-dessus
		{192, 224_000, true},
		{192, 0, true}, // inconnu
	} {
		if got := tc.q.NeedsTranscode(tc.bitrate); got != tc.want {
			t.Errorf("%v depuis %d : %v", tc.q, tc.bitrate, got)
		}
	}
	for s, ok := range map[string]bool{"": true, "original": true, "128": true, "0": false, "127": false, "-1": false} {
		if _, err := ParseQuality(s); (err == nil) != ok {
			t.Errorf("ParseQuality(%q) : %v", s, err)
		}
	}
}

func TestProbe(t *testing.T) {
	dir := t.TempDir()
	flac, mp3 := filepath.Join(dir, "-a:b.flac"), filepath.Join(dir, "b.MP3")
	testaudio.Make(t, flac, 2, map[string]string{"title": "Été", "ALBUMARTIST": "Zoé", "track": "3/12"})
	testaudio.Make(t, mp3, 5, map[string]string{"title": "Été"}, "-q:a", "4")
	info, err := Probe(t.Context(), flac)
	if err != nil {
		t.Fatal(err)
	}
	if info.Codec != "flac" || info.Duration != 2*time.Second || info.SampleRate != 44100 || info.Channels != 2 ||
		info.Bitrate < 300_000 || info.Tags["title"] != "Été" || info.Tags["track"] != "3/12" {
		t.Errorf("flac : %+v", info)
	}
	info, err = Probe(t.Context(), mp3)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(mp3)
	if err != nil {
		t.Fatal(err)
	}
	average := float64(st.Size()*8) / 5
	if ratio := float64(info.Bitrate) / average; info.Codec != "mp3" || ratio < 0.95 || ratio > 1.05 || info.Tags["title"] != "Été" {
		t.Errorf("mp3 de %.0f b/s en moyenne : %+v", average, info)
	}

	// Une liste de lecture déguisée ne doit pas faire lire un autre fichier.
	fake := filepath.Join(dir, "piege.mp3")
	os.WriteFile(fake, []byte("#EXTM3U\n#EXTINF:1,\nfile://"+flac+"\n#EXT-X-ENDLIST\n"), 0o644)
	if info, err := Probe(t.Context(), fake); err == nil {
		t.Errorf("faux MP3 accepté : %+v", info)
	}
}
