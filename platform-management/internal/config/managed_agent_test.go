package config

import (
	"strings"
	"testing"
)

// Test values only: a fake operator token and a documentation host.
const testOperatorToken = "mul_test0000000000000000000000000000000000"

func managedAgentEnv() map[string]string {
	env := resendEnv()
	env["DELEGORA_API_BASE_URL"] = "https://delegora-server.example.test:8080"
	env["MANAGED_AGENT_OPERATOR_TOKEN"] = testOperatorToken
	return env
}

func TestManagedAgentOffByDefault(t *testing.T) {
	cfg, err := load(resendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ManagedAgent.Configured() || cfg.ManagedAgent.APIBaseURL != "" || cfg.ManagedAgent.OperatorToken != "" {
		t.Errorf("managed agent = %+v, want unconfigured", cfg.ManagedAgent)
	}
}

func TestManagedAgentSettingsLoad(t *testing.T) {
	cfg, err := load(managedAgentEnv())
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.ManagedAgent
	if !m.Configured() || m.APIBaseURL != "https://delegora-server.example.test:8080" || m.OperatorToken != testOperatorToken {
		t.Errorf("managed agent = %+v", m)
	}
}

func TestManagedAgentHalfConfiguredIsNotConfigured(t *testing.T) {
	for _, drop := range []string{"DELEGORA_API_BASE_URL", "MANAGED_AGENT_OPERATOR_TOKEN"} {
		env := managedAgentEnv()
		delete(env, drop)
		cfg, err := load(env)
		if err != nil {
			t.Fatalf("without %s: %v", drop, err)
		}
		if cfg.ManagedAgent.Configured() {
			t.Errorf("without %s the API counts as configured", drop)
		}
	}
}

func TestManagedAgentValidationNamesVariableNeverValue(t *testing.T) {
	cases := []struct {
		variable, value string
	}{
		{"DELEGORA_API_BASE_URL", "https://delegora-server.example.test:8080/"},
		{"DELEGORA_API_BASE_URL", "delegora-server.example.test:8080"},
		{"DELEGORA_API_BASE_URL", "ftp://delegora-server.example.test"},
		// The operator token travels in a header, so plain http is for loopback only.
		{"DELEGORA_API_BASE_URL", "http://delegora-server.example.test:8080"},
		{"DELEGORA_API_BASE_URL", "http://delegora-server.example.test:8080"},
		{"DELEGORA_API_BASE_URL", "http://localhost.example.test"},
		{"DELEGORA_API_BASE_URL", "http://delegora-server.example.test?x=1"},
		{"MANAGED_AGENT_OPERATOR_TOKEN", "not-a-token-value"},
		{"MANAGED_AGENT_OPERATOR_TOKEN", "mul-wrong-prefix-value"},
	}
	for _, tc := range cases {
		env := managedAgentEnv()
		env[tc.variable] = tc.value
		_, err := load(env)
		if err == nil {
			t.Errorf("%s=%q loaded", tc.variable, tc.value)
			continue
		}
		if got := variables(err); len(got) != 1 || got[0] != tc.variable {
			t.Errorf("%s=%q: variables = %v", tc.variable, tc.value, got)
		}
		if strings.Contains(err.Error(), tc.value) {
			t.Errorf("%s error shows its value: %v", tc.variable, err)
		}
	}
}

func TestManagedAgentPlainHTTPIsForLoopbackOnly(t *testing.T) {
	for _, base := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://127.1.2.3", "http://[::1]:8080", "https://delegora-server.example.test"} {
		env := managedAgentEnv()
		env["DELEGORA_API_BASE_URL"] = base
		cfg, err := load(env)
		if err != nil {
			t.Errorf("DELEGORA_API_BASE_URL=%q: %v", base, err)
			continue
		}
		if cfg.ManagedAgent.APIBaseURL != base {
			t.Errorf("DELEGORA_API_BASE_URL=%q loaded as %q", base, cfg.ManagedAgent.APIBaseURL)
		}
	}
}
