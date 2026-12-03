package config

import (
	"testing"
	"time"
)

func TestFleetOffByDefault(t *testing.T) {
	cfg, err := load(resendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Fleet.Configured() || cfg.Fleet.TokenTTL != 720*time.Hour {
		t.Errorf("fleet = %+v, want off with a 720h token", cfg.Fleet)
	}
}

func TestFleetSettingsLoad(t *testing.T) {
	env := resendEnv()
	env["PLATFORM_FLEET_API_URL"] = "https://api.example.test"
	env["PLATFORM_FLEET_GATEWAY_URL"] = "https://gateway.example.test"
	env["PLATFORM_FLEET_TOKEN_TTL"] = "48h"
	cfg, err := load(env)
	if err != nil {
		t.Fatal(err)
	}
	f := cfg.Fleet
	if !f.Configured() || f.APIURL != "https://api.example.test" || f.GatewayURL != "https://gateway.example.test" || f.TokenTTL != 48*time.Hour {
		t.Errorf("fleet = %+v", f)
	}
}

func TestFleetRejectsBadValues(t *testing.T) {
	for name, kv := range map[string][2]string{
		"relative api url":  {"PLATFORM_FLEET_API_URL", "api.example.test"},
		"trailing slash":    {"PLATFORM_FLEET_API_URL", "https://api.example.test/"},
		"credentials":       {"PLATFORM_FLEET_GATEWAY_URL", "https://u:p@gateway.example.test"},
		"not a duration":    {"PLATFORM_FLEET_TOKEN_TTL", "soon"},
		"ttl under an hour": {"PLATFORM_FLEET_TOKEN_TTL", "10m"},
		"ttl over 90 days":  {"PLATFORM_FLEET_TOKEN_TTL", "2200h"},
	} {
		env := resendEnv()
		env[kv[0]] = kv[1]
		if _, err := load(env); err == nil {
			t.Errorf("%s: load succeeded, want an error", name)
		}
	}
}
