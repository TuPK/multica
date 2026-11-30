package daemon

import "testing"

// A daemon started with no server flag or env var must reach the production
// server, so the default has to normalize to that server's HTTPS base.
func TestDefaultServerURLIsProduction(t *testing.T) {
	got, err := NormalizeServerBaseURL(DefaultServerURL)
	if err != nil {
		t.Fatalf("NormalizeServerBaseURL(%q) error: %v", DefaultServerURL, err)
	}
	if want := "https://app.delegora.io.vn"; got != want {
		t.Fatalf("default server base = %q, want %q", got, want)
	}
}
