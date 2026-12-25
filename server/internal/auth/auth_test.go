package auth

import (
	"strings"
	"testing"
)

func TestPassword(t *testing.T) {
	ctx := t.Context()
	hash, err := HashPassword(ctx, "motdepasse é")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		hash, password string
		ok             bool
	}{
		{hash, "motdepasse é", true},
		{hash, "motdepasse e", false},
		{hash, "", false},
		{"", "motdepasse é", false},
	} {
		if ok, err := CheckPassword(ctx, tc.hash, tc.password); err != nil || ok != tc.ok {
			t.Errorf("%q : %v, %v", tc.password, ok, err)
		}
	}
	if _, err := CheckPassword(ctx, "abc", "motdepasse"); err == nil {
		t.Error("hachage illisible accepté")
	}
	for _, p := range []string{"court", strings.Repeat("a", 257)} {
		if _, err := HashPassword(ctx, p); err != ErrPasswordLength {
			t.Errorf("longueur %d : %v", len(p), err)
		}
	}
}
