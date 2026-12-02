package audit

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// MaxUserAgentChars is the longest user agent an audit row keeps.
const MaxUserAgentChars = 200

// Origin is where a staff action came from. It fills the ip, user_agent and request_id
// columns of an audit row. It never holds a free-text value of the user: the user agent
// is cut and stripped of control characters, and the request id is a short token.
type Origin struct {
	IP        string
	UserAgent string
	RequestID string
}

// NewOrigin cleans the raw values of a request. A request id that is empty or not a
// short token of letters, digits, dot, dash and underscore is replaced by a random one,
// so every action has an id.
func NewOrigin(ip, userAgent, requestID string) Origin {
	return Origin{IP: ip, UserAgent: cleanUserAgent(userAgent), RequestID: cleanRequestID(requestID)}
}

// Apply sets the origin on e and returns it.
func (o Origin) Apply(e Entry) Entry {
	e.IP, e.UserAgent, e.RequestID = o.IP, o.UserAgent, o.RequestID
	return e
}

func cleanUserAgent(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > MaxUserAgentChars {
		s = string([]rune(s)[:MaxUserAgentChars])
	}
	return s
}

func cleanRequestID(s string) string {
	ok := s != "" && len(s) <= 64
	for i := 0; ok && i < len(s); i++ {
		c := s[i]
		ok = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_'
	}
	if ok {
		return s
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
