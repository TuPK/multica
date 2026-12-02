package paymentaccount

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestNewVerificationCodeHasTheShapeAndIsRandom(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		c, err := NewVerificationCode()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidVerificationCode(c) || len(c) != 11 || !strings.HasPrefix(c, "VRF") {
			t.Fatalf("code %q has the wrong shape", c)
		}
		if seen[c] {
			t.Fatalf("code %q repeated", c)
		}
		seen[c] = true
	}
}

func TestExtractVerificationCode(t *testing.T) {
	const code = "VRFABCDEFGH"
	for _, c := range []struct{ name, note, want string }{
		{"plain", code, code},
		{"inside a bank note", "MBVCB.123456.chuyen khoan " + code + ".CT tu 0000", code},
		{"lower case with spaces and hyphens", "vrf-abcd efgh", code},
		{"same code twice", code + " " + code, code},
		{"two different codes", code + " VRFJKLMNPQR", ""},
		{"too short", "VRFABCDEF", ""},
		{"characters outside the alphabet", "VRFABCDEFG0", ""},
		{"an order transfer code", "MULABCDEFGH", ""},
		{"empty", "", ""},
	} {
		if got := ExtractVerificationCode(c.note); got != c.want {
			t.Errorf("%s: ExtractVerificationCode(%q) = %q, want %q", c.name, c.note, got, c.want)
		}
	}
}

// The table keeps a hash that is bound to the version, never the code.
func TestVerificationCodeHashIsSaltedByVersion(t *testing.T) {
	var a, b pgtype.UUID
	if err := a.Scan("aaaaaaaa-0000-0000-0000-000000000001"); err != nil {
		t.Fatal(err)
	}
	if err := b.Scan("aaaaaaaa-0000-0000-0000-000000000002"); err != nil {
		t.Fatal(err)
	}
	h := hashVerificationCode(a, "VRFABCDEFGH")
	if len(h) != 64 || strings.Contains(h, "VRFABCDEFGH") {
		t.Fatalf("hash = %q", h)
	}
	if h == hashVerificationCode(b, "VRFABCDEFGH") || h == hashVerificationCode(a, "VRFABCDEFGJ") {
		t.Fatal("the hash does not depend on the version and the code")
	}
}

func TestVerificationDoesNotPrintTheCode(t *testing.T) {
	v := Verification{PaymentAccountID: "id", Code: "VRFABCDEFGH", Amount: VerificationAmount}
	for _, s := range []string{fmt.Sprint(v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v), slog.GroupValue(slog.Any("v", v)).String()} {
		if strings.Contains(s, "VRFABCDEFGH") {
			t.Errorf("output shows the code: %s", s)
		}
	}
}
