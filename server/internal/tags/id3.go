package tags

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"unicode/utf16"
)

const (
	maxID3        = 100 << 20
	unsyncTag     = 0x80 // drapeaux de l'en-tête
	extendedTag   = 0x40
	footerTag     = 0x10
	unsyncFrame   = 0x02 // second octet de drapeaux d'un cadre ID3v2.4
	frameHeadSize = 10
)

var id3Names = map[Field]string{
	Title: "TIT2", Artist: "TPE1", Album: "TALB", AlbumArtist: "TPE2",
	TrackNo: "TRCK", DiscNo: "TPOS", Year: "TDRC", Genre: "TCON",
}

// id3v22 traduit les cadres d'ID3v2.2 dont le contenu n'a pas changé depuis.
var id3v22 = map[string]string{
	"TT1": "TIT1", "TT2": "TIT2", "TT3": "TIT3", "TP1": "TPE1", "TP2": "TPE2", "TP3": "TPE3", "TP4": "TPE4",
	"TAL": "TALB", "TRK": "TRCK", "TPA": "TPOS", "TYE": "TYER", "TCO": "TCON", "TCM": "TCOM", "TCP": "TCMP",
	"TBP": "TBPM", "TEN": "TENC", "TCR": "TCOP", "TPB": "TPUB", "TRC": "TSRC", "TXX": "TXXX", "COM": "COMM",
	"ULT": "USLT",
}

type id3Frame struct {
	id    string
	flags [2]byte
	data  []byte
}

func syncsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

func putSyncsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

// id3Length donne la taille totale d'un tag d'après ses 10 premiers octets.
func id3Length(head []byte) int {
	n := 10 + syncsafe(head[6:10])
	if head[3] == 4 && head[5]&footerTag != 0 {
		n += 10
	}
	return n
}

// rewriteID3 réécrit le tag et laisse r au début du son.
func rewriteID3(w *bufio.Writer, r *bufio.Reader, c Changes) error {
	version := byte(4)
	var frames []id3Frame
	if head, err := r.Peek(10); err == nil && string(head[:3]) == "ID3" {
		size := id3Length(head)
		if size > maxID3 {
			return ErrDamaged
		}
		raw := make([]byte, size)
		if _, err := io.ReadFull(r, raw); err != nil {
			return ErrDamaged
		}
		if version, frames, err = parseID3(raw); err != nil {
			return err
		}
	}

	var drop []string
	var fresh []id3Frame
	for field := Title; field <= Genre; field++ {
		value, ok := c.Text[field]
		if !ok {
			continue
		}
		id := id3Names[field]
		if field == Year {
			// L'année a changé de nom ; le jour et l'heure ne la complètent plus.
			drop = append(drop, "TDRC", "TYER", "TDAT", "TIME")
			if version == 3 {
				id = "TYER"
			}
		} else {
			drop = append(drop, id)
		}
		if value != "" {
			fresh = append(fresh, id3Frame{id: id, data: id3Text(version, value)})
		}
	}
	frames = slices.DeleteFunc(frames, func(f id3Frame) bool { return slices.Contains(drop, f.id) })
	if c.Cover != nil {
		frames = slices.DeleteFunc(frames, func(f id3Frame) bool { return f.id == "APIC" && isFront(uint32(pictureKind(f))) })
		fresh = append(fresh, id3Frame{id: "APIC", data: slices.Concat([]byte("\x00image/jpeg\x00\x03\x00"), c.Cover)})
	}
	// Les nouveaux cadres en tête : la nouvelle pochette passe avant les autres images.
	frames = append(fresh, frames...)

	var body bytes.Buffer
	for _, f := range frames {
		body.WriteString(f.id)
		if version == 4 {
			body.Write(putSyncsafe(len(f.data)))
		} else {
			body.Write(binary.BigEndian.AppendUint32(nil, uint32(len(f.data))))
		}
		body.Write(f.flags[:])
		body.Write(f.data)
	}
	if body.Len() == 0 {
		return nil
	}
	body.Write(make([]byte, 1024)) // marge pour de futures modifications
	if body.Len() > maxID3 {
		return ErrDamaged
	}
	w.WriteString("ID3")
	w.Write([]byte{version, 0, 0})
	w.Write(putSyncsafe(body.Len()))
	_, err := w.Write(body.Bytes())
	return err
}

// parseID3 découpe un tag en cadres, au format ID3v2.3 ou 2.4.
func parseID3(raw []byte) (version byte, frames []id3Frame, err error) {
	version, flags := raw[3], raw[5]
	if version < 2 || version > 4 {
		return 0, nil, ErrDamaged
	}
	body := raw[10 : 10+syncsafe(raw[6:10])]
	if version < 4 && flags&unsyncTag != 0 {
		body = bytes.ReplaceAll(body, []byte{0xff, 0}, []byte{0xff})
	}
	if version == 2 {
		frames, err := parseID3v22(body)
		return 3, frames, err
	}
	if flags&extendedTag != 0 {
		if len(body) < 4 {
			return 0, nil, ErrDamaged
		}
		skip := syncsafe(body)
		if version == 3 {
			skip = 4 + int(binary.BigEndian.Uint32(body))
		}
		if skip < 4 || skip > len(body) {
			return 0, nil, ErrDamaged
		}
		body = body[skip:]
	}
	for len(body) >= frameHeadSize && body[0] != 0 {
		if !validID(body[:4]) {
			return 0, nil, ErrDamaged
		}
		size := int(binary.BigEndian.Uint32(body[4:]))
		// Certains logiciels écrivent les tailles d'ID3v2.4 comme en 2.3.
		if version == 4 && (!frameFollows(body, size) || frameFollows(body, syncsafe(body[4:]))) {
			size = syncsafe(body[4:])
		}
		if size < 0 || size > len(body)-frameHeadSize {
			return 0, nil, ErrDamaged
		}
		f := id3Frame{id: string(body[:4]), flags: [2]byte{body[8], body[9]}, data: body[frameHeadSize : frameHeadSize+size]}
		if version == 4 && flags&unsyncTag != 0 {
			f.flags[1] |= unsyncFrame
		}
		frames = append(frames, f)
		body = body[frameHeadSize+size:]
	}
	return version, frames, nil
}

// frameFollows indique si un cadre de cette taille est suivi d'un autre cadre,
// de remplissage ou de la fin du tag.
func frameFollows(body []byte, size int) bool {
	if size < 0 || size > len(body)-frameHeadSize {
		return false
	}
	rest := body[frameHeadSize+size:]
	return len(rest) == 0 || rest[0] == 0 || len(rest) >= 4 && validID(rest[:4])
}

func validID(id []byte) bool {
	for _, c := range id {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func parseID3v22(body []byte) (frames []id3Frame, err error) {
	for len(body) >= 6 && body[0] != 0 {
		id := string(body[:3])
		size := int(body[3])<<16 | int(body[4])<<8 | int(body[5])
		if !validID(body[:3]) || size > len(body)-6 {
			return nil, ErrDamaged
		}
		data := body[6 : 6+size]
		body = body[6+size:]
		if id == "PIC" && len(data) > 5 {
			mime := map[string]string{"JPG": "image/jpeg", "PNG": "image/png"}[string(data[1:4])]
			if mime != "" {
				frames = append(frames, id3Frame{id: "APIC", data: slices.Concat(data[:1], []byte(mime+"\x00"), data[4:])})
			}
		} else if modern := id3v22[id]; modern != "" {
			frames = append(frames, id3Frame{id: modern, data: data})
		}
	}
	return frames, nil
}

// pictureKind lit le rôle d'une image, ou -1 s'il est illisible.
func pictureKind(f id3Frame) int {
	if len(f.data) > 1 {
		if end := bytes.IndexByte(f.data[1:], 0); end >= 0 && len(f.data) > end+2 && f.flags[1]&^unsyncFrame == 0 {
			return int(f.data[end+2])
		}
	}
	return -1
}

func id3Text(version byte, s string) []byte {
	if version == 4 {
		return append([]byte{3}, s...) // UTF-8
	}
	out := []byte{1, 0xff, 0xfe} // UTF-16 avec marque d'ordre
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}
