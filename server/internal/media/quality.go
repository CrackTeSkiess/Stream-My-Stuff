package media

import (
	"fmt"
	"strconv"
)

// Quality est le débit maximum demandé, en kb/s. Original (0) : aucun maximum.
type Quality int

const Original Quality = 0

// Qualities liste les choix proposés aux applications.
var Qualities = []Quality{Original, 256, 192, 128, 96, 64}

func (q Quality) String() string {
	if q == Original {
		return "original"
	}
	return strconv.Itoa(int(q))
}

// ParseQuality lit le paramètre « quality ». Vide, il vaut Original.
func ParseQuality(s string) (Quality, error) {
	if s == "" {
		return Original, nil
	}
	for _, q := range Qualities {
		if q.String() == s {
			return q, nil
		}
	}
	return 0, fmt.Errorf("qualité inconnue, valeurs possibles : %v", Qualities)
}

// NeedsTranscode indique s'il faut convertir une source de ce débit (en bits
// par seconde). Un fichier déjà assez léger est envoyé tel quel : le convertir
// l'alourdirait ou l'abîmerait pour rien. Les 5 % de marge évitent de convertir
// un MP3 variable dont la moyenne dépasse à peine le maximum.
func (q Quality) NeedsTranscode(sourceBitrate int) bool {
	if q == Original {
		return false
	}
	return sourceBitrate <= 0 || sourceBitrate > int(q)*1050
}
