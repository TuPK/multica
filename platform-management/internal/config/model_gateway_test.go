package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestModelGatewayIsNotConfiguredByDefault(t *testing.T) {
	cfg, err := load(resendEnv())
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.ModelGateway
	if m.UpstreamKey != "" || len(m.Prices) != 0 || m.UpstreamURL != "https://api.anthropic.com" {
		t.Errorf("model gateway = %+v, want key and prices unset", m)
	}
}

func TestModelGatewaySettingsLoad(t *testing.T) {
	env := resendEnv()
	env["PLATFORM_MODEL_UPSTREAM_KEY"] = "fake-key-value"
	env["PLATFORM_MODEL_UPSTREAM_URL"] = "https://provider.example.test"
	env["PLATFORM_MODEL_PRICE_JSON"] = `{"model-a":{"input":1,"output":2,"cache_read":0.5},"model-b":{"input":3,"output":4}}`
	cfg, err := load(env)
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.ModelGateway
	if m.UpstreamKey != "fake-key-value" || m.UpstreamURL != "https://provider.example.test" {
		t.Errorf("model gateway = %+v", m)
	}
	if got := m.Prices["model-a"]; got != (ModelPrice{Input: 1, Output: 2, CacheRead: 0.5, CacheWrite: 1}) {
		t.Errorf("model-a = %+v, want an omitted cache write to default to the input price", got)
	}
	if got := m.Prices["model-b"]; got != (ModelPrice{Input: 3, Output: 4, CacheRead: 3, CacheWrite: 3}) {
		t.Errorf("model-b = %+v", got)
	}
}

func TestModelGatewayRejectsBadValuesWithoutEchoingThem(t *testing.T) {
	for name, kv := range map[string][2]string{
		"relative url":    {"PLATFORM_MODEL_UPSTREAM_URL", "provider.example.test"},
		"prices not json": {"PLATFORM_MODEL_PRICE_JSON", "secret-looking-text"},
		"price missing":   {"PLATFORM_MODEL_PRICE_JSON", `{"m":{"input":1}}`},
		"price negative":  {"PLATFORM_MODEL_PRICE_JSON", `{"m":{"input":-1,"output":1}}`},
		"unknown field":   {"PLATFORM_MODEL_PRICE_JSON", `{"m":{"input":1,"output":1,"extra":2}}`},
	} {
		t.Run(name, func(t *testing.T) {
			env := resendEnv()
			env[kv[0]] = kv[1]
			_, err := load(env)
			if err == nil || !strings.Contains(err.Error(), kv[0]) {
				t.Fatalf("err = %v, want one naming %s", err, kv[0])
			}
			if strings.Contains(err.Error(), kv[1]) {
				t.Fatalf("the error echoes the value: %v", err)
			}
		})
	}
}

func TestPrintingTheConfigDoesNotShowTheProviderKey(t *testing.T) {
	env := resendEnv()
	env["PLATFORM_MODEL_UPSTREAM_KEY"] = "fake-key-value"
	cfg, err := load(env)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg), fmt.Sprint(cfg.ModelGateway)} {
		if strings.Contains(out, "fake-key-value") {
			t.Fatal("the provider key is in a printed config")
		}
	}
}

// The caps are set in the console and kept in the database. A cap variable of the first
// gateway is not read any more: it does not fail the load and it does not set a cap.
func TestTheCapVariablesAreNotReadAnyMore(t *testing.T) {
	env := resendEnv()
	env["PLATFORM_MODEL_CAP_WORKSPACE_MONTHLY_USD"] = "lots"
	env["PLATFORM_MODEL_CAP_GLOBAL_DAILY_USD"] = "-1"
	if _, err := load(env); err != nil {
		t.Fatalf("load failed on a cap variable that is not read: %v", err)
	}
}
