package paymentaccount

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// Every value here is made up. The account number, the holder's name and the
// bank are not real; the key is the bytes 0 to 31 and protects nothing.
const (
	sampleNumber = "1234500067"
	sampleName   = "FAKE TEST ACCOUNT HOLDER"
	sampleBIN    = "999999"
	sampleBank   = "Fakebank"
)

var (
	sampleKey      = bytes.Repeat([]byte{0x11}, 32)
	otherKey       = bytes.Repeat([]byte{0x22}, 32)
	sampleID       = uuidOf(1)
	otherID        = uuidOf(2)
	sampleVersion  = int32(3)
	sampleCreator  = uuidOf(9)
	sampleBase64   = base64.StdEncoding.EncodeToString(sampleKey)
	sampleHexKey   = hex.EncodeToString(sampleKey)
	forbiddenInLog = []string{sampleNumber, sampleName}
)

func uuidOf(n byte) pgtype.UUID {
	var b [16]byte
	b[15] = n
	return pgtype.UUID{Bytes: b, Valid: true}
}

func newCipher(t *testing.T, key []byte, keyID int) *Cipher {
	t.Helper()
	c, err := NewCipher(key, keyID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// sampleRow seals the sample account under sampleKey as the row (id, version).
func sampleRow(t *testing.T, id pgtype.UUID, version int32) db.PlatformPaymentAccount {
	t.Helper()
	s, err := newCipher(t, sampleKey, CurrentKeyID).Seal(id, version, sampleNumber, sampleName)
	if err != nil {
		t.Fatal(err)
	}
	return db.PlatformPaymentAccount{
		ID: id, Version: version, State: StatePendingActivation, Currency: "VND",
		BankBin: sampleBIN, BankShortName: sampleBank,
		AccountNumberSealed: s.AccountNumberSealed, AccountNameSealed: s.AccountNameSealed,
		KeyID: s.KeyID, AccountLast4: s.AccountLast4, Fingerprint: s.Fingerprint,
		CreatedBy: sampleCreator, ChangeReason: "test",
	}
}

func TestSealThenOpenRoundTrips(t *testing.T) {
	row := sampleRow(t, sampleID, sampleVersion)
	got, err := newCipher(t, sampleKey, CurrentKeyID).Open(row)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccountNumber != sampleNumber || got.AccountName != sampleName {
		t.Fatal("opened values differ from the sealed ones")
	}
	if row.AccountLast4 != "0067" {
		t.Fatalf("last4 = %q, want 0067", row.AccountLast4)
	}
	for _, sealed := range [][]byte{row.AccountNumberSealed, row.AccountNameSealed} {
		if bytes.Contains(sealed, []byte(sampleNumber)) || bytes.Contains(sealed, []byte(sampleName)) {
			t.Fatal("sealed value contains the plain text")
		}
	}
}

func TestSealUsesAFreshNonce(t *testing.T) {
	c := newCipher(t, sampleKey, CurrentKeyID)
	a, _ := c.Seal(sampleID, sampleVersion, sampleNumber, sampleName)
	b, _ := c.Seal(sampleID, sampleVersion, sampleNumber, sampleName)
	if bytes.Equal(a.AccountNumberSealed, b.AccountNumberSealed) {
		t.Fatal("two seals of the same value are identical")
	}
	if got, want := len(a.AccountNumberSealed), 12+len(sampleNumber)+16; got != want {
		t.Fatalf("sealed length = %d, want %d (12-byte nonce, text, 16-byte tag)", got, want)
	}
}

func TestOpenRefusesAWrongBinding(t *testing.T) {
	good := sampleRow(t, sampleID, sampleVersion)
	c := newCipher(t, sampleKey, CurrentKeyID)

	cases := map[string]func(r *db.PlatformPaymentAccount){
		"another row id":  func(r *db.PlatformPaymentAccount) { r.ID = otherID },
		"another version": func(r *db.PlatformPaymentAccount) { r.Version++ },
		"columns swapped": func(r *db.PlatformPaymentAccount) {
			r.AccountNumberSealed, r.AccountNameSealed = r.AccountNameSealed, r.AccountNumberSealed
		},
		"tampered number":   func(r *db.PlatformPaymentAccount) { r.AccountNumberSealed = flipLastBit(r.AccountNumberSealed) },
		"tampered name":     func(r *db.PlatformPaymentAccount) { r.AccountNameSealed = flipLastBit(r.AccountNameSealed) },
		"short number":      func(r *db.PlatformPaymentAccount) { r.AccountNumberSealed = r.AccountNumberSealed[:10] },
		"another key id":    func(r *db.PlatformPaymentAccount) { r.KeyID = 2 },
		"wrong last4":       func(r *db.PlatformPaymentAccount) { r.AccountLast4 = "9999" },
		"wrong fingerprint": func(r *db.PlatformPaymentAccount) { r.Fingerprint = c.Fingerprint("9999900067") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			row := good
			mutate(&row)
			_, err := c.Open(row)
			if err == nil {
				t.Fatal("opened a row it must refuse")
			}
			assertNoLeak(t, err.Error())
		})
	}
}

func TestOpenRefusesAnotherKey(t *testing.T) {
	row := sampleRow(t, sampleID, sampleVersion)
	if _, err := newCipher(t, otherKey, CurrentKeyID).Open(row); err == nil {
		t.Fatal("opened under another key")
	}
}

func TestOpenRefusesAnotherCipherKeyID(t *testing.T) {
	row := sampleRow(t, sampleID, sampleVersion)
	if _, err := newCipher(t, sampleKey, 2).Open(row); err == nil {
		t.Fatal("a cipher for key id 2 opened a row sealed under key id 1")
	}
}

func TestSealRefusesBadInput(t *testing.T) {
	c := newCipher(t, sampleKey, CurrentKeyID)
	for name, call := range map[string]func() error{
		"no id":         func() error { _, err := c.Seal(pgtype.UUID{}, 1, sampleNumber, sampleName); return err },
		"zero version":  func() error { _, err := c.Seal(sampleID, 0, sampleNumber, sampleName); return err },
		"empty number":  func() error { _, err := c.Seal(sampleID, 1, "", sampleName); return err },
		"four chars":    func() error { _, err := c.Seal(sampleID, 1, "1234", sampleName); return err },
		"blank number":  func() error { _, err := c.Seal(sampleID, 1, "     12", sampleName); return err },
		"empty name":    func() error { _, err := c.Seal(sampleID, 1, sampleNumber, "  "); return err },
		"short key":     func() error { _, err := NewCipher(sampleKey[:16], 1); return err },
		"zero key id":   func() error { _, err := NewCipher(sampleKey, 0); return err },
		"negative id":   func() error { _, err := NewCipher(sampleKey, -1); return err },
		"no key at all": func() error { _, err := NewCipher(nil, 1); return err },
	} {
		if call() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestFingerprint(t *testing.T) {
	c := newCipher(t, sampleKey, CurrentKeyID)
	fp := c.Fingerprint(sampleNumber)
	if len(fp) != 64 {
		t.Fatalf("fingerprint length = %d, want 64 hex digits", len(fp))
	}
	if strings.Contains(fp, sampleNumber) {
		t.Fatal("fingerprint contains the number")
	}
	if fp != c.Fingerprint(" "+sampleNumber+" ") {
		t.Error("fingerprint changes with surrounding spaces")
	}
	if fp == c.Fingerprint("1234500068") {
		t.Error("two numbers share a fingerprint")
	}
	if fp == newCipher(t, otherKey, CurrentKeyID).Fingerprint(sampleNumber) {
		t.Error("two keys give the same fingerprint")
	}
	// The fingerprint is not an HMAC under the sealing key itself.
	if fp == hmacHex(sampleKey, sampleNumber) {
		t.Error("fingerprint uses the sealing key directly, not a derived key")
	}
}

func TestParseKey(t *testing.T) {
	for name, raw := range map[string]string{"base64": sampleBase64, "hex": sampleHexKey, "padded": "  " + sampleBase64 + "\n"} {
		got, err := ParseKey(raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !bytes.Equal(got, sampleKey) {
			t.Errorf("%s: decoded to another key", name)
		}
	}
	for name, raw := range map[string]string{
		"empty":     "",
		"not key":   "%%%not-a-key%%%",
		"too short": base64.StdEncoding.EncodeToString(sampleKey[:16]),
		"hex short": sampleHexKey[:32],
		"too long":  base64.StdEncoding.EncodeToString(append(sampleKey, 0)),
	} {
		_, err := ParseKey(raw)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if raw != "" && strings.Contains(err.Error(), raw) {
			t.Errorf("%s: error repeats the value", name)
		}
	}
}

func TestMaskAccountNumber(t *testing.T) {
	for number, want := range map[string]string{
		sampleNumber:             "****0067",
		" " + sampleNumber + " ": "****0067",
		"12345":                  "****2345",
		"1234":                   "****",
		"12":                     "****",
		"":                       "****",
		"    ":                   "****",
	} {
		if got := MaskAccountNumber(number); got != want {
			t.Errorf("MaskAccountNumber(%q) = %q, want %q", number, got, want)
		}
	}
}

func TestPaymentAccountStringShowsBankAndLastFour(t *testing.T) {
	a := FromRow(sampleRow(t, sampleID, sampleVersion))
	if got, want := a.String(), "Fakebank ****0067"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if got := (PaymentAccount{BankShortName: sampleBank}).String(); got != "Fakebank ****" {
		t.Fatalf("String() without last4 = %q", got)
	}
}

func TestLoggingNeverShowsTheNumberOrTheName(t *testing.T) {
	row := sampleRow(t, sampleID, sampleVersion)
	acct := FromRow(row)
	opened, err := newCipher(t, sampleKey, CurrentKeyID).Open(row)
	if err != nil {
		t.Fatal(err)
	}

	var text, js bytes.Buffer
	loggers := []*slog.Logger{
		slog.New(slog.NewTextHandler(&text, nil)),
		slog.New(slog.NewJSONHandler(&js, nil)),
	}
	for _, l := range loggers {
		l.Info("account", "account", acct, "ptr", &acct, "opened", opened, "opened_ptr", &opened, "row", row)
		l.Info("grouped", slog.Any("a", acct))
		l.Error("failed", "err", fmt.Errorf("wrap: %v", acct))
	}
	assertNoLeak(t, text.String())
	assertNoLeak(t, js.String())
	if !strings.Contains(text.String(), "****0067") || !strings.Contains(js.String(), "****0067") {
		t.Errorf("log lacks the masked number:\n%s\n%s", text.String(), js.String())
	}

	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		assertNoLeak(t, fmt.Sprintf(verb, acct))
		assertNoLeak(t, fmt.Sprintf(verb, &acct))
		assertNoLeak(t, fmt.Sprintf(verb, opened))
		assertNoLeak(t, fmt.Sprintf(verb, &opened))
		assertNoLeak(t, fmt.Sprintf(verb, []PaymentAccount{acct}))
		assertNoLeak(t, fmt.Sprintf(verb, struct{ A PaymentAccount }{acct}))
	}
}

func TestCheckKey(t *testing.T) {
	ctx := context.Background()
	row := sampleRow(t, sampleID, sampleVersion)

	t.Run("an empty table passes with or without a key", func(t *testing.T) {
		for _, key := range [][]byte{nil, sampleKey} {
			if err := CheckKey(ctx, key, &fakeSampler{}); err != nil {
				t.Fatalf("key %v: %v", key != nil, err)
			}
		}
	})
	t.Run("rows with the right key pass", func(t *testing.T) {
		if err := CheckKey(ctx, sampleKey, &fakeSampler{count: 1, row: row}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("rows with no key fail and name the variable", func(t *testing.T) {
		err := CheckKey(ctx, nil, &fakeSampler{count: 1, row: row})
		if err == nil || !strings.Contains(err.Error(), EnvKey) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("rows with the wrong key fail without repeating it", func(t *testing.T) {
		err := CheckKey(ctx, otherKey, &fakeSampler{count: 1, row: row})
		if err == nil || !strings.Contains(err.Error(), EnvKey) {
			t.Fatalf("err = %v", err)
		}
		assertNoLeak(t, err.Error())
	})
	t.Run("a key of the wrong size fails", func(t *testing.T) {
		if err := CheckKey(ctx, sampleKey[:5], &fakeSampler{count: 1, row: row}); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("a row deleted between the count and the read passes", func(t *testing.T) {
		if err := CheckKey(ctx, sampleKey, &fakeSampler{count: 1, sampleErr: pgx.ErrNoRows}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a database error fails", func(t *testing.T) {
		boom := errors.New("boom")
		if err := CheckKey(ctx, sampleKey, &fakeSampler{countErr: boom}); !errors.Is(err, boom) {
			t.Fatalf("count error: %v", err)
		}
		if err := CheckKey(ctx, sampleKey, &fakeSampler{count: 1, sampleErr: boom}); !errors.Is(err, boom) {
			t.Fatalf("sample error: %v", err)
		}
	})
}

type fakeSampler struct {
	count     int64
	row       db.PlatformPaymentAccount
	countErr  error
	sampleErr error
}

func (f *fakeSampler) CountPaymentAccounts(context.Context) (int64, error) {
	return f.count, f.countErr
}
func (f *fakeSampler) SamplePaymentAccount(context.Context) (db.PlatformPaymentAccount, error) {
	return f.row, f.sampleErr
}

func assertNoLeak(t *testing.T, out string) {
	t.Helper()
	for _, secret := range forbiddenInLog {
		if strings.Contains(out, secret) {
			t.Fatalf("output contains a value that must stay hidden: %q", out)
		}
	}
}

func flipLastBit(b []byte) []byte {
	out := append([]byte(nil), b...)
	out[len(out)-1] ^= 1
	return out
}
