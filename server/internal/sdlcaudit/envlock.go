package sdlcaudit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const lockPoll = 200 * time.Millisecond

// LockEnvironment waits until no other test on this machine uses host ("name:port"). Two
// measurements at the same time would disturb each other.
func LockEnvironment(ctx context.Context, home, host string) (release func(), waited time.Duration, err error) {
	sum := sha256.Sum256([]byte(strings.ToLower(host)))
	dir := filepath.Join(home, ".delegora", "audit-locks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, 0, err
	}
	f, err := openLock(filepath.Join(dir, hex.EncodeToString(sum[:])+".lock"))
	if err != nil {
		return nil, 0, err
	}
	start := time.Now()
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return nil, 0, err
		}
		if ok {
			return func() { f.Close() }, time.Since(start), nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, time.Since(start), context.Cause(ctx)
		case <-time.After(lockPoll):
		}
	}
}
