package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// MaxImage est la taille maximale d'une image acceptée.
const MaxImage = 20 << 20

var ErrBadImage = errors.New("cette image est illisible ; formats acceptés : JPEG, PNG et WebP")

// CoverSizes liste les tailles proposées, en pixels.
var CoverSizes = []int{300, 1000}

// Covers fabrique les pochettes réduites et les garde sur le disque.
type Covers struct {
	dir   string
	slots chan struct{} // une page d'albums en demande beaucoup à la fois
}

func NewCovers(dir string) (*Covers, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return &Covers{dir: dir, slots: make(chan struct{}, 2)}, nil
}

// Open donne la pochette réduite. key change avec l'image ; source est un
// fichier audio dont on extrait la pochette, ou une image.
func (c *Covers) Open(ctx context.Context, key, source string, size int) (*os.File, error) {
	path := filepath.Join(c.dir, fmt.Sprintf("%s-%d.jpg", key, size))
	if f, err := os.Open(path); err == nil {
		return f, nil
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if f, err := os.Open(path); err == nil {
		return f, nil // faite pendant l'attente
	}
	var jpeg []byte
	var err error
	if Supported(source) {
		jpeg, err = scale(ctx, inputArgs(source), nil, size)
	} else {
		var data []byte
		if data, err = readImage(source); err == nil {
			jpeg, err = ResizeImage(ctx, data, size)
		}
	}
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(c.dir, "*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(jpeg)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return nil, err
	}
	return os.Open(path)
}

func readImage(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > MaxImage {
		return nil, ErrBadImage
	}
	return os.ReadFile(path)
}

// ResizeImage convertit une image en JPEG tenant dans un carré de size pixels.
func ResizeImage(ctx context.Context, data []byte, size int) ([]byte, error) {
	demuxer := map[string]string{
		"image/jpeg": "jpeg_pipe", "image/png": "png_pipe", "image/webp": "webp_pipe",
	}[http.DetectContentType(data)]
	if demuxer == "" {
		return nil, ErrBadImage
	}
	return scale(ctx, []string{"-protocol_whitelist", "pipe", "-f", demuxer, "-i", "pipe:0"}, data, size)
}

func scale(ctx context.Context, input []string, stdin []byte, size int) ([]byte, error) {
	s := strconv.Itoa(size)
	// max_pixels arrête les images minuscules sur le disque mais géantes en mémoire.
	args := append([]string{"-v", "error", "-threads", "1", "-max_pixels", "60000000"}, input...)
	args = append(args, "-map", "0:v:0", "-frames:v", "1", "-map_metadata", "-1",
		"-vf", "scale='min("+s+",iw)':'min("+s+",ih)':force_original_aspect_ratio=decrease,format=yuvj420p",
		"-c:v", "mjpeg", "-q:v", "3", "-f", "mjpeg", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	stderr := &head{}
	cmd.Stderr = stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(out) == 0 {
		return nil, fmt.Errorf("%w (%s)", ErrBadImage, stderr)
	}
	return out, nil
}
