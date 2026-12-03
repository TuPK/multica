package config

import (
	"errors"
	"strings"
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

func TestFleetCapDefaultsToZeroAndLoads(t *testing.T) {
	cfg, err := load(resendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Fleet.MaxNodes != 0 || cfg.Fleet.QueueDSN != "" {
		t.Errorf("fleet = %+v, want no cap and no queue DSN", cfg.Fleet)
	}
	env := resendEnv()
	env["PLATFORM_FLEET_MAX_NODES"] = "12"
	env["PLATFORM_FLEET_QUEUE_DSN"] = "postgres://reader@db.example.test/server"
	cfg, err = load(env)
	if err != nil || cfg.Fleet.MaxNodes != 12 || cfg.Fleet.QueueDSN == "" {
		t.Fatalf("fleet = %+v, err = %v", cfg.Fleet, err)
	}
	for _, bad := range []string{"-1", "many", "10001", "1.5"} {
		env := resendEnv()
		env["PLATFORM_FLEET_MAX_NODES"] = bad
		if _, err := load(env); err == nil {
			t.Errorf("PLATFORM_FLEET_MAX_NODES=%q loaded, want an error", bad)
		}
	}
}

func TestFleetDriverDefaultsOffAndSelectsDocker(t *testing.T) {
	cfg, err := load(resendEnv())
	if err != nil || cfg.Fleet.Driver != "" {
		t.Fatalf("fleet = %+v, err = %v, want no driver", cfg.Fleet, err)
	}
	env := resendEnv()
	env["PLATFORM_FLEET_DRIVER"] = "docker"
	cfg, err = load(env)
	if err != nil || cfg.Fleet.Driver != "docker" {
		t.Fatalf("fleet = %+v, err = %v, want the docker driver", cfg.Fleet, err)
	}
}

func TestFleetDriverRejectsOtherValues(t *testing.T) {
	for _, bad := range []string{"podman", "Docker", "true", "1"} {
		env := resendEnv()
		env["PLATFORM_FLEET_DRIVER"] = bad
		_, err := load(env)
		if err == nil {
			t.Errorf("PLATFORM_FLEET_DRIVER=%q loaded, want an error", bad)
			continue
		}
		var ce *Error
		if !errors.As(err, &ce) || ce.Variable != "PLATFORM_FLEET_DRIVER" || strings.Contains(err.Error(), bad) {
			t.Errorf("PLATFORM_FLEET_DRIVER=%q: err = %v, want a message naming the variable and not the value", bad, err)
		}
	}
}
