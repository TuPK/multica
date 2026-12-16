package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/cli"
)

// With auto-update off, a newer release is recorded for /health and nothing is
// installed (D14). The check itself keeps running.
func TestTryAutoUpdate_ReportsNewerReleaseWhenAutoUpdateIsOff(t *testing.T) {
	d, restartCalls := newAutoUpdateTestDaemon(t, "v1.261216.10")
	d.cfg.AutoUpdateEnabled = false
	withStubRelease(t, &cli.GitHubRelease{TagName: "v1.261217.10"}, nil)

	d.tryAutoUpdate(context.Background())

	if got := d.waitingRelease(); got != "v1.261217.10" {
		t.Fatalf("waitingRelease() = %q, want v1.261217.10", got)
	}
	if restartCalls.Load() != 0 {
		t.Fatal("daemon restarted while auto-update is off")
	}
}

func TestTryAutoUpdate_ClearsWaitingReleaseWhenCurrent(t *testing.T) {
	d, _ := newAutoUpdateTestDaemon(t, "v1.261217.10")
	d.cfg.AutoUpdateEnabled = false
	d.setWaitingRelease("v1.261218.1")
	withStubRelease(t, &cli.GitHubRelease{TagName: "v1.261217.10"}, nil)

	d.tryAutoUpdate(context.Background())

	if got := d.waitingRelease(); got != "" {
		t.Fatalf("waitingRelease() = %q after the daemon caught up, want empty", got)
	}
}

func TestTryAutoUpdate_NoWaitingReleaseOnFetchError(t *testing.T) {
	d, _ := newAutoUpdateTestDaemon(t, "v1.261216.10")
	d.cfg.AutoUpdateEnabled = false
	withStubRelease(t, nil, errors.New("network down"))

	d.tryAutoUpdate(context.Background())

	if got := d.waitingRelease(); got != "" {
		t.Fatalf("waitingRelease() = %q after a failed check, want empty", got)
	}
}

// Enabled and idle: the same release is installed, not just reported.
func TestTryAutoUpdate_InstallsWhenAutoUpdateIsOn(t *testing.T) {
	d, restartCalls := newAutoUpdateTestDaemon(t, "v1.261216.10")
	withStubRelease(t, &cli.GitHubRelease{TagName: "v1.261217.10"}, nil)

	var upgradedTo string
	d.runUpdateFn = func(target string) (string, error) {
		upgradedTo = target
		return "upgraded", nil
	}

	d.tryAutoUpdate(context.Background())

	if upgradedTo != "v1.261217.10" {
		t.Fatalf("runUpdateFn called with %q, want v1.261217.10", upgradedTo)
	}
	if restartCalls.Load() != 1 {
		t.Fatalf("triggerRestart fired %d times, want 1", restartCalls.Load())
	}
}

// The health fields keep their names and the update field is omitted when
// there is nothing waiting.
func TestHealthResponseReportsAutoUpdateState(t *testing.T) {
	body, err := json.Marshal(HealthResponse{AutoUpdateEnabled: false})
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, `"auto_update_enabled":false`) {
		t.Fatalf("health JSON %s lacks auto_update_enabled", text)
	}
	if strings.Contains(text, "update_available") {
		t.Fatalf("health JSON %s should omit update_available when nothing waits", text)
	}

	body, err = json.Marshal(HealthResponse{AutoUpdateEnabled: false, UpdateAvailable: "v1.261217.10"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"update_available":"v1.261217.10"`) {
		t.Fatalf("health JSON %s lacks update_available", body)
	}
}
