// Package media s'appuie sur ffmpeg et ffprobe pour analyser et convertir l'audio.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Info décrit un fichier audio.
type Info struct {
	Codec      string
	Bitrate    int // bits par seconde ; moyenne si le débit est variable
	SampleRate int
	Channels   int
	Duration   time.Duration
	Tags       map[string]string // clés en minuscules
}

// demuxers associe les extensions acceptées au format ffmpeg. Le format est
// imposé à ffmpeg : sans cela, un fichier piégé (liste de lecture renommée en
// .mp3) pourrait lui faire ouvrir d'autres fichiers.
var demuxers = map[string]string{".flac": "flac", ".mp3": "mp3"}

func Supported(path string) bool { return demuxers[strings.ToLower(filepath.Ext(path))] != "" }

func inputArgs(path string) []string {
	return []string{"-protocol_whitelist", "file", "-f", demuxers[strings.ToLower(filepath.Ext(path))], "-i", "file:" + path}
}

// Probe lit les caractéristiques et les tags d'un fichier.
func Probe(ctx context.Context, path string) (Info, error) {
	if !Supported(path) {
		return Info{}, errors.New("format non pris en charge")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := append([]string{"-v", "error", "-show_format", "-show_streams", "-select_streams", "a:0", "-of", "json"}, inputArgs(path)...)
	cmd := exec.CommandContext(ctx, "ffprobe", args...)
	stderr := &head{}
	cmd.Stderr = stderr
	out, err := cmd.Output()
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe : %w : %s", err, stderr)
	}
	var data struct {
		Streams []struct {
			CodecName  string            `json:"codec_name"`
			SampleRate string            `json:"sample_rate"`
			Channels   int               `json:"channels"`
			BitRate    string            `json:"bit_rate"`
			Tags       map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			BitRate  string            `json:"bit_rate"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &data); err != nil {
		return Info{}, fmt.Errorf("réponse de ffprobe illisible : %w", err)
	}
	seconds, _ := strconv.ParseFloat(data.Format.Duration, 64)
	if len(data.Streams) == 0 || !(seconds > 0) {
		return Info{}, errors.New("aucun son lisible dans ce fichier")
	}
	st := data.Streams[0]
	info := Info{
		Codec:    st.CodecName,
		Channels: st.Channels,
		Duration: time.Duration(seconds * float64(time.Second)),
		Tags:     map[string]string{},
	}
	info.SampleRate, _ = strconv.Atoi(st.SampleRate)
	// Le débit du flux est préféré à celui du fichier, qui compte la pochette.
	if info.Bitrate, _ = strconv.Atoi(st.BitRate); info.Bitrate == 0 {
		info.Bitrate, _ = strconv.Atoi(data.Format.BitRate)
	}
	for _, tags := range []map[string]string{st.Tags, data.Format.Tags} {
		for k, v := range tags {
			if v = strings.TrimSpace(strings.ToValidUTF8(v, "")); v != "" {
				info.Tags[strings.ToLower(k)] = v
			}
		}
	}
	return info, nil
}

// head garde le début de la sortie d'erreur d'un programme, sans jamais grossir.
type head struct{ buf bytes.Buffer }

func (t *head) Write(p []byte) (int, error) {
	if room := 2048 - t.buf.Len(); room > 0 {
		t.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (t *head) String() string { return strings.TrimSpace(t.buf.String()) }
