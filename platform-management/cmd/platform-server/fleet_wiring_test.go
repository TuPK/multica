package main

import (
	"context"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/config"
	"github.com/TuPK/multica/platform-management/internal/fleet"
)

func TestFleetDriverIsOffUnlessDockerIsSelected(t *testing.T) {
	if _, ok := newFleetDriver(config.Fleet{APIURL: "https://api.example.test"}).(fleet.UnavailableDriver); !ok {
		t.Error("an unset PLATFORM_FLEET_DRIVER must keep the unavailable driver")
	}
	if _, ok := newFleetDriver(config.Fleet{Driver: config.FleetDriverDocker}).(*fleet.DockerDriver); !ok {
		t.Error("PLATFORM_FLEET_DRIVER=docker must select the Docker driver")
	}
}

func TestFleetQueueNeedsDockerAndADSN(t *testing.T) {
	for name, f := range map[string]config.Fleet{
		"driver off, no dsn":  {},
		"driver off, dsn set": {QueueDSN: "postgres://reader@192.0.2.1/server"},
		"docker, no dsn":      {Driver: config.FleetDriverDocker},
	} {
		q, closeQ, err := newFleetQueue(context.Background(), f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		closeQ()
		if _, ok := q.(fleet.NoQueue); !ok {
			t.Errorf("%s: queue = %T, want NoQueue", name, q)
		}
	}
	// A DSN that cannot be parsed is reported, and the error never carries it.
	_, _, err := newFleetQueue(context.Background(), config.Fleet{Driver: config.FleetDriverDocker, QueueDSN: "%zz secret"})
	if err == nil {
		t.Fatal("a bad queue DSN loaded, want an error")
	}
	if got := err.Error(); len(got) == 0 || strings.Contains(got, "secret") {
		t.Errorf("error = %q", got)
	}
}
