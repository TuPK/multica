package fleet

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// TokenPrefix starts every node token. The Delegora server routes a token with
// this prefix to /api/v1/pat/verify.
const TokenPrefix = "mcn_"

const tokenRandomBytes = 32

// NewToken returns a new node token and the hash to store for it. The token is
// 256 random bits, so a plain SHA-256 is enough to store; there is no password
// to stretch.
func NewToken() (plain, hash string, err error) {
	b := make([]byte, tokenRandomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("fleet: read random bytes: %w", err)
	}
	plain = TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	return plain, HashToken(plain), nil
}

// HashToken returns the lower-case hex SHA-256 of a token.
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}
