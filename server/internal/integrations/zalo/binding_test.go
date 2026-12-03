package zalo

import (
	"errors"
	"testing"

	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// The binding-token table is shared by every chat adapter. A token minted for
// another channel must not bind a Zalo account when redeemed here.
func TestZaloBindingTokenFromAnotherChannelIsInvalid(t *testing.T) {
	if err := validateBindingTokenChannel(db.ChannelBindingToken{ChannelType: "telegram"}); !errors.Is(err, ErrBindingTokenInvalid) {
		t.Fatalf("telegram token error = %v, want ErrBindingTokenInvalid", err)
	}
	if err := validateBindingTokenChannel(db.ChannelBindingToken{ChannelType: string(TypeZalo)}); err != nil {
		t.Fatalf("zalo token error = %v", err)
	}
}

func TestZaloBindingTokensAreRandomAndHashedForStorage(t *testing.T) {
	a, err := randomBindingToken(32)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := randomBindingToken(32)
	if a == b || len(a) < 40 {
		t.Fatalf("tokens a=%q b=%q", a, b)
	}
	if h := hashBindingToken(a); h == a || len(h) != 64 {
		t.Fatalf("hash = %q", h)
	}
}
