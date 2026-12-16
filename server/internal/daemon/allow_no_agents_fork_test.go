package daemon

import (
	"errors"
	"testing"
)

// With allow_no_agents set and no AI tool installed, startup may continue
// without registering a runtime. Discovery adds runtimes once a tool appears.
func TestStartupMayProceedWithoutRuntimesWhenAllowNoAgents(t *testing.T) {
	noRuntimes := errNoWorkspaceRuntimesRegistered

	t.Run("allowed with no agent installed", func(t *testing.T) {
		d := &Daemon{cfg: Config{AllowNoAgents: true}}
		if !d.startupMayProceedWithoutRuntimes(noRuntimes) {
			t.Fatal("startup refused although allow_no_agents is set and no agent is installed")
		}
	})

	t.Run("refused without the flag", func(t *testing.T) {
		d := &Daemon{cfg: Config{AllowNoAgents: false}}
		if d.startupMayProceedWithoutRuntimes(noRuntimes) {
			t.Fatal("startup allowed without allow_no_agents")
		}
	})

	t.Run("refused for other errors", func(t *testing.T) {
		d := &Daemon{cfg: Config{AllowNoAgents: true}}
		if d.startupMayProceedWithoutRuntimes(errors.New("server unreachable")) {
			t.Fatal("startup allowed for an error unrelated to missing runtimes")
		}
	})

	t.Run("refused when an agent is already available", func(t *testing.T) {
		d := &Daemon{cfg: Config{AllowNoAgents: true}}
		agents := map[string]AgentEntry{"claude": {}}
		d.agentsAvailable.Store(&agents)
		if d.startupMayProceedWithoutRuntimes(noRuntimes) {
			t.Fatal("startup allowed although an agent is available and nothing registered")
		}
	})
}
