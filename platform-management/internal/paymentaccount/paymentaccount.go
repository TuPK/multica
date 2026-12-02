// Package paymentaccount seals and shows the bank account that receives
// transfers for orders (table platform_payment_account).
//
// The account number and name are sealed with AES-256-GCM under the key in
// EnvKey, with the 12-byte nonce in front, the same layout as internal/mfa and
// server/internal/util/secretbox. The authenticated data binds each sealed
// value to its table, column, row id and version, so a value copied to another
// row, column or version does not open. The key lives outside the database and
// the repository. There is no KMS: the key is one environment variable, and
// whoever can read the service's environment and the database can open the
// values. KeyID names that key so a later rotation can tell old rows from new.
//
// Nothing here returns the full account number except Cipher.Open, which the
// check at activation and the code that builds transfer instructions call. No
// route shows the number. Every other value that carries the account prints
// masked.
package paymentaccount

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
)

const (
	// EnvKey names the variable holding the 32-byte key, as base64 or as 64
	// hex digits. It is separate from the MFA key and has no default.
	EnvKey = "PLATFORM_PAYMENT_CONFIG_KEY"

	// CurrentKeyID is the key_id written with every sealed row. The one key in
	// EnvKey is key 1.
	CurrentKeyID = 1

	keySize = 32

	tableName        = "platform_payment_account"
	columnNumber     = "account_number_sealed"
	columnName       = "account_name_sealed"
	fingerprintLabel = "delegora/platform_payment_account/fingerprint/v1"

	maskStars = "****"
	// last4Len is how many trailing characters of the number are kept in
	// account_last4 and in the masked form.
	last4Len = 4
)

// ParseKey decodes the value of EnvKey: 64 hex digits or standard base64, both
// of 32 bytes. The error never repeats the value.
func ParseKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	var key []byte
	if len(raw) == 2*keySize {
		if k, err := hex.DecodeString(raw); err == nil {
			key = k
		}
	}
	if key == nil {
		k, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, errors.New("is neither base64 nor hex")
		}
		key = k
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("decodes to %d bytes, expected %d", len(key), keySize)
	}
	return key, nil
}

// Cipher seals and opens the account columns and computes fingerprints.
type Cipher struct {
	aead           cipher.AEAD
	fingerprintKey []byte
	keyID          int
}

// NewCipher returns a Cipher for a 32-byte key. keyID is the key_id it writes
// and the only one it opens.
func NewCipher(key []byte, keyID int) (*Cipher, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("paymentaccount: key must be %d bytes", keySize)
	}
	if keyID <= 0 {
		return nil, errors.New("paymentaccount: key id must be positive")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// The fingerprint key is derived, so the HMAC never runs under the key that
	// encrypts.
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(fingerprintLabel))
	return &Cipher{aead: aead, fingerprintKey: mac.Sum(nil), keyID: keyID}, nil
}

// Sealed holds the columns that Seal computes for one account.
type Sealed struct {
	AccountNumberSealed []byte
	AccountNameSealed   []byte
	KeyID               int32
	AccountLast4        string
	Fingerprint         string
}

// Seal seals the number and the name for the row with this id and version. The
// number must be longer than the four characters that account_last4 keeps, so
// the clear column never holds the whole number.
func (c *Cipher) Seal(id pgtype.UUID, version int32, number, name string) (Sealed, error) {
	if !id.Valid {
		return Sealed{}, errors.New("paymentaccount: id is required")
	}
	if version <= 0 {
		return Sealed{}, errors.New("paymentaccount: version must be positive")
	}
	number = strings.TrimSpace(number)
	if len([]rune(number)) <= last4Len {
		return Sealed{}, fmt.Errorf("paymentaccount: account number must be longer than %d characters", last4Len)
	}
	if strings.TrimSpace(name) == "" {
		return Sealed{}, errors.New("paymentaccount: account name is required")
	}
	sealedNumber, err := c.seal(aad(columnNumber, id, version), []byte(number))
	if err != nil {
		return Sealed{}, err
	}
	sealedName, err := c.seal(aad(columnName, id, version), []byte(name))
	if err != nil {
		return Sealed{}, err
	}
	return Sealed{
		AccountNumberSealed: sealedNumber,
		AccountNameSealed:   sealedName,
		KeyID:               int32(c.keyID),
		AccountLast4:        last4(number),
		Fingerprint:         c.Fingerprint(number),
	}, nil
}

// Plaintext is an opened account. Printing it, logging it or formatting it
// with any verb shows no value.
type Plaintext struct {
	AccountNumber string
	AccountName   string
}

const redacted = "[redacted payment account]"

func (Plaintext) String() string   { return redacted }
func (Plaintext) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (Plaintext) LogValue() slog.Value { return slog.StringValue(redacted) }

// Open returns the number and the name sealed in row. It fails when the row's
// key_id is not this Cipher's, when either value does not open under this key
// and this row's id and version, or when the opened number does not match the
// row's account_last4 and fingerprint. The error names no value.
func (c *Cipher) Open(row db.PlatformPaymentAccount) (Plaintext, error) {
	if int(row.KeyID) != c.keyID {
		return Plaintext{}, fmt.Errorf("paymentaccount: row was sealed under key id %d, this key is id %d", row.KeyID, c.keyID)
	}
	number, err := c.open(aad(columnNumber, row.ID, row.Version), row.AccountNumberSealed)
	if err != nil {
		return Plaintext{}, err
	}
	name, err := c.open(aad(columnName, row.ID, row.Version), row.AccountNameSealed)
	if err != nil {
		return Plaintext{}, err
	}
	n := string(number)
	if row.AccountLast4 != last4(n) || !c.fingerprintEqual(n, row.Fingerprint) {
		return Plaintext{}, errors.New("paymentaccount: opened number does not match the row's last four characters and fingerprint")
	}
	return Plaintext{AccountNumber: n, AccountName: string(name)}, nil
}

// Fingerprint returns the hex HMAC-SHA256 of the account number under a key
// derived from the sealing key. Two numbers differ if and only if their
// fingerprints differ, so a change is detectable without storing the number.
func (c *Cipher) Fingerprint(number string) string {
	mac := hmac.New(sha256.New, c.fingerprintKey)
	mac.Write([]byte(strings.TrimSpace(number)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Cipher) fingerprintEqual(number, fingerprint string) bool {
	return subtle.ConstantTimeCompare([]byte(c.Fingerprint(number)), []byte(fingerprint)) == 1
}

func (c *Cipher) seal(ad, plain []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("paymentaccount: read random nonce: %w", err)
	}
	return c.aead.Seal(nonce, nonce, plain, ad), nil
}

func (c *Cipher) open(ad, sealed []byte) ([]byte, error) {
	ns := c.aead.NonceSize()
	if len(sealed) < ns+c.aead.Overhead() {
		return nil, errors.New("paymentaccount: sealed value too short")
	}
	plain, err := c.aead.Open(nil, sealed[:ns], sealed[ns:], ad)
	if err != nil {
		return nil, errors.New("paymentaccount: sealed value does not open")
	}
	return plain, nil
}

// aad is the authenticated data: table, column, account id and version.
func aad(column string, id pgtype.UUID, version int32) []byte {
	return []byte(tableName + "|" + column + "|" + id.String() + "|" + strconv.Itoa(int(version)))
}

func last4(number string) string {
	r := []rune(strings.TrimSpace(number))
	if len(r) <= last4Len {
		return ""
	}
	return string(r[len(r)-last4Len:])
}

// MaskAccountNumber shows the last four characters of number behind four
// stars. A number of four characters or fewer shows only the stars, so a short
// value is never shown whole.
func MaskAccountNumber(number string) string {
	l := last4(number)
	if l == "" {
		return maskStars
	}
	return maskStars + l
}
