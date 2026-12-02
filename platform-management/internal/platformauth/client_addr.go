package platformauth

import "net/http"

// ClientAddr returns the address of the client of r without its port, for the audit
// trail. It follows the same rule as the access check: X-Forwarded-For counts only from a
// loopback peer. It returns "" when the peer address cannot be read.
func ClientAddr(r *http.Request) string {
	ip, ok := clientIP(r)
	if !ok {
		return ""
	}
	return ip.String()
}
