package entitlement

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestManagedMachineGateNameIsTheWireName(t *testing.T) {
	if string(GateManagedMachine) != "managed_machine" {
		t.Fatalf("GateManagedMachine = %q, want managed_machine", GateManagedMachine)
	}
	if !GateManagedMachine.valid() {
		t.Fatal("managed_machine is not a valid gate")
	}
}

func managedMachinePolicy(gate *wireGate) wirePolicy {
	policy := samplePolicy(2, 4, 60, ActionEnforce)
	if gate != nil {
		policy.Gates["managed_machine"] = *gate
	}
	return policy
}

func TestManagedMachineEntitledReadsThePlan(t *testing.T) {
	zero := 0
	cases := []struct {
		name string
		gate *wireGate
		want bool
	}{
		// A plan that includes a feature is an `off` gate (nothing to refuse).
		{"plan includes it", &wireGate{Action: "off"}, true},
		{"plan excludes it", &wireGate{Action: "enforce", Limit: &zero}, false},
		{"observe is not an entitlement", &wireGate{Action: "observe", Limit: &zero}, false},
		// An older platform does not send the gate. Every other fork gate reads
		// an absent gate as `off` (allowed); this one costs money, so absent
		// must read as not entitled.
		{"platform does not send the gate", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, ws := clientFor(t, managedMachinePolicy(tc.gate))
			if got := ManagedMachineEntitled(context.Background(), client, ws); got != tc.want {
				t.Fatalf("ManagedMachineEntitled = %v, want %v", got, tc.want)
			}
		})
	}
}

// Every failure of the entitlement source fails open for the other gates. A
// managed machine costs money, so each of them reads as not entitled here.
func TestManagedMachineEntitledFailsClosed(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()

	if ManagedMachineEntitled(ctx, nil, ws) {
		t.Error("a nil provider read as entitled")
	}

	var disabled *Client
	if ManagedMachineEntitled(ctx, disabled, ws) {
		t.Error("a disabled client read as entitled")
	}

	down := httptest.NewServer(statusHandler(http.StatusInternalServerError))
	t.Cleanup(down.Close)
	if ManagedMachineEntitled(ctx, newTestClient(t, down.URL, nil), ws) {
		t.Error("an unreachable platform read as entitled")
	}

	bad := httptest.NewServer(bodyHandler(http.StatusOK, `{"schema_version":1`))
	t.Cleanup(bad.Close)
	if ManagedMachineEntitled(ctx, newTestClient(t, bad.URL, nil), ws) {
		t.Error("an unreadable policy read as entitled")
	}

	if ManagedMachineEntitled(ctx, nil, uuid.Nil) {
		t.Error("the nil workspace read as entitled")
	}
	client, _ := clientFor(t, managedMachinePolicy(&wireGate{Action: "off"}))
	if ManagedMachineEntitled(ctx, client, uuid.Nil) {
		t.Error("the nil workspace read as entitled")
	}
}
