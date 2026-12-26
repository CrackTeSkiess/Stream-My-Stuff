// Package testaudio fabrique des fichiers audio pour les tests.
package testaudio

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// Make crée un fichier dont le format suit l'extension. Le son est du bruit,
// pour que le FLAC garde un débit réaliste. args s'ajoute à la commande ffmpeg.
func Make(t testing.TB, path string, seconds int, tags map[string]string, args ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := []string{"-v", "error", "-y", "-f", "lavfi", "-i",
		"anoisesrc=r=44100:a=0.3:seed=1:d=" + strconv.Itoa(seconds), "-ac", "2"}
	for k, v := range tags {
		cmd = append(cmd, "-metadata", k+"="+v)
	}
	cmd = append(append(cmd, args...), path)
	if out, err := exec.Command("ffmpeg", cmd...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg : %v\n%s", err, out)
	}
}

// Picture crée une image de la taille donnée, par exemple « 640x480 ».
func Picture(t testing.TB, path, size string) {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=s="+size, "-frames:v", "1", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg : %v\n%s", err, out)
	}
}
