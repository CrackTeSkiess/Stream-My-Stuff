// Package tags modifie les tags des fichiers FLAC et MP3. Seuls les champs
// demandés changent : le son et les autres informations sont recopiés tels quels.
package tags

import (
	"bufio"
	"errors"
	"io"
)

type Field int

const (
	Title Field = iota
	Artist
	Album
	AlbumArtist
	TrackNo
	DiscNo
	Year
	Genre
)

// Changes liste ce qu'il faut modifier. Un texte vide retire le champ.
type Changes struct {
	Text  map[Field]string
	Cover []byte // nouvelle pochette en JPEG, nil pour garder l'actuelle
}

func (c Changes) Empty() bool { return len(c.Text) == 0 && c.Cover == nil }

// ErrDamaged : les tags sont illisibles, donc impossibles à modifier sans risque.
var ErrDamaged = errors.New("les tags de ce fichier sont abîmés, il ne peut pas être modifié")

// Rewrite copie src vers dst avec les changements demandés. format vaut
// « flac » ou « mp3 ».
func Rewrite(dst io.Writer, src io.Reader, format string, c Changes) error {
	r := bufio.NewReaderSize(src, 256<<10)
	w := bufio.NewWriterSize(dst, 256<<10)
	var err error
	switch format {
	case "flac":
		err = rewriteFLAC(w, r, c)
	case "mp3":
		err = rewriteID3(w, r, c)
	default:
		err = errors.New("les tags de ce format ne peuvent pas être modifiés")
	}
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		return err
	}
	return w.Flush()
}
