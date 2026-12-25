package tags

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	_ "image/jpeg"
	"io"
	"slices"
	"strings"
)

const (
	flacPadding = 1
	flacComment = 4
	flacPicture = 6
	maxBlock    = 1<<24 - 1
	paddingSize = 4096
)

// vorbisNames donne pour chaque champ le nom à écrire, suivi des variantes à
// retirer pour qu'elles ne contredisent pas la nouvelle valeur.
var vorbisNames = map[Field][]string{
	Title:       {"TITLE"},
	Artist:      {"ARTIST"},
	Album:       {"ALBUM"},
	AlbumArtist: {"ALBUMARTIST", "ALBUM ARTIST", "ALBUM_ARTIST"},
	TrackNo:     {"TRACKNUMBER", "TRACK"},
	DiscNo:      {"DISCNUMBER", "DISC"},
	Year:        {"DATE", "YEAR"},
	Genre:       {"GENRE"},
}

type flacBlock struct {
	kind byte
	data []byte
}

// rewriteFLAC réécrit les métadonnées et laisse r au début du son.
func rewriteFLAC(w *bufio.Writer, r *bufio.Reader, c Changes) error {
	// Certains logiciels ajoutent un tag ID3 devant le FLAC : on le retire.
	if head, err := r.Peek(10); err == nil && string(head[:3]) == "ID3" {
		if _, err := r.Discard(id3Length(head)); err != nil {
			return ErrDamaged
		}
	}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != "fLaC" {
		return ErrDamaged
	}
	var blocks []flacBlock
	comment := -1
	for last := false; !last; {
		var head [4]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return ErrDamaged
		}
		last = head[0]&0x80 != 0
		b := flacBlock{kind: head[0] & 0x7f}
		b.data = make([]byte, int(head[1])<<16|int(head[2])<<8|int(head[3]))
		if _, err := io.ReadFull(r, b.data); err != nil {
			return ErrDamaged
		}
		if b.kind == flacPadding {
			continue
		}
		if b.kind == flacComment && comment < 0 {
			comment = len(blocks)
		}
		blocks = append(blocks, b)
	}
	if len(blocks) == 0 || blocks[0].kind != 0 {
		return ErrDamaged
	}

	if len(c.Text) > 0 {
		if comment < 0 {
			comment = 1
			blocks = slices.Insert(blocks, 1, flacBlock{flacComment, make([]byte, 8)})
		}
		data, err := editComment(blocks[comment].data, c.Text)
		if err != nil {
			return err
		}
		blocks[comment].data = data
	}
	if c.Cover != nil {
		picture, err := pictureBlock(c.Cover)
		if err != nil {
			return err
		}
		blocks = slices.DeleteFunc(blocks, func(b flacBlock) bool {
			return b.kind == flacPicture && len(b.data) >= 4 && isFront(binary.BigEndian.Uint32(b.data))
		})
		at := slices.IndexFunc(blocks, func(b flacBlock) bool { return b.kind == flacPicture })
		if at < 0 {
			at = len(blocks)
		}
		blocks = slices.Insert(blocks, at, flacBlock{flacPicture, picture})
	}

	w.WriteString("fLaC")
	for _, b := range blocks {
		if len(b.data) > maxBlock {
			return ErrDamaged
		}
		w.Write([]byte{b.kind, byte(len(b.data) >> 16), byte(len(b.data) >> 8), byte(len(b.data))})
		w.Write(b.data)
	}
	w.Write([]byte{0x80 | flacPadding, 0, paddingSize >> 8, paddingSize & 0xff})
	_, err := w.Write(make([]byte, paddingSize))
	return err
}

// isFront reconnaît la pochette avant (3) et les images sans rôle précis (0).
func isFront(kind uint32) bool { return kind == 3 || kind == 0 }

func editComment(data []byte, text map[Field]string) ([]byte, error) {
	next := func() ([]byte, bool) {
		if len(data) < 4 {
			return nil, false
		}
		n := binary.LittleEndian.Uint32(data)
		if uint64(n) > uint64(len(data)-4) {
			return nil, false
		}
		v := data[4 : 4+n]
		data = data[4+n:]
		return v, true
	}
	vendor, ok := next()
	if !ok || len(data) < 4 {
		return nil, ErrDamaged
	}
	count := binary.LittleEndian.Uint32(data)
	data = data[4:]

	drop := map[string]bool{}
	for field := range text {
		for _, name := range vorbisNames[field] {
			drop[name] = true
		}
	}
	var entries [][]byte
	for range count {
		entry, ok := next()
		if !ok {
			return nil, ErrDamaged
		}
		name, _, _ := bytes.Cut(entry, []byte("="))
		if !drop[strings.ToUpper(string(name))] {
			entries = append(entries, entry)
		}
	}
	for field := Title; field <= Genre; field++ {
		if v := text[field]; v != "" {
			entries = append(entries, []byte(vorbisNames[field][0]+"="+v))
		}
	}

	var out bytes.Buffer
	put := func(v []byte) {
		out.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(v))))
		out.Write(v)
	}
	put(vendor)
	out.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(entries))))
	for _, e := range entries {
		put(e)
	}
	return out.Bytes(), nil
}

func pictureBlock(jpeg []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(jpeg))
	if err != nil {
		return nil, err
	}
	const mime = "image/jpeg"
	be := binary.BigEndian
	b := be.AppendUint32(nil, 3)
	b = append(be.AppendUint32(b, uint32(len(mime))), mime...)
	b = be.AppendUint32(b, 0) // description
	b = be.AppendUint32(b, uint32(cfg.Width))
	b = be.AppendUint32(b, uint32(cfg.Height))
	b = be.AppendUint32(b, 24) // bits par pixel
	b = be.AppendUint32(b, 0)  // pas de palette
	b = be.AppendUint32(b, uint32(len(jpeg)))
	return append(b, jpeg...), nil
}
