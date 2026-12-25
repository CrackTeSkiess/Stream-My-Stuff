// Package auth hache les mots de passe et crée les jetons de session.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Paramètres Argon2id : 19 Mio et 2 passes, supportables par un Pi 3.
const (
	argonMemory = 19 * 1024
	argonTime   = 2
	argonLanes  = 1
	keyLen      = 32
)

const (
	minPassword = 8
	maxPassword = 256
)

var ErrPasswordLength = fmt.Errorf("le mot de passe doit faire entre %d et %d caractères", minPassword, maxPassword)

// slots limite les hachages simultanés, donc la mémoire utilisée et le rythme
// auquel on peut essayer des mots de passe.
var slots = make(chan struct{}, 2)

func derive(ctx context.Context, password string, salt []byte, time, memory uint32, lanes uint8) ([]byte, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(password), salt, time, memory, lanes, keyLen), nil
}

func HashPassword(ctx context.Context, password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < minPassword || n > maxPassword {
		return "", ErrPasswordLength
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	sum, err := derive(ctx, password, salt, argonTime, argonMemory, argonLanes)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonLanes,
		enc.EncodeToString(salt), enc.EncodeToString(sum)), nil
}

// CheckPassword compare un mot de passe à un hachage. Avec un hachage vide
// (compte inconnu), elle fait le même travail puis refuse, pour que la durée ne
// révèle pas quels comptes existent.
func CheckPassword(ctx context.Context, hash, password string) (bool, error) {
	if utf8.RuneCountInString(password) > maxPassword {
		return false, nil
	}
	if hash == "" {
		_, err := derive(ctx, password, make([]byte, 16), argonTime, argonMemory, argonLanes)
		return false, err
	}
	invalid := errors.New("hachage de mot de passe illisible")
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, invalid
	}
	var memory, time uint32
	var lanes uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &lanes); err != nil {
		return false, invalid
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false, invalid
	}
	got, err := derive(ctx, password, salt, time, memory, lanes)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// NewToken crée un jeton de session. Seule son empreinte est enregistrée.
func NewToken() (token string, hash []byte) {
	token = rand.Text() + rand.Text()
	return token, HashToken(token)
}

func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
