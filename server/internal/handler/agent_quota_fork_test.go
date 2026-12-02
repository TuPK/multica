package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/testutil"
)

type agentQuotaBody struct {
	Limit *int64 `json:"limit"`
	Used  int64  `json:"used"`
}

func getAgentQuota(t *testing.T, ws string) agentQuotaBody {
	t.Helper()
	var out agentQuotaBody
	testutil.Call(t, testHandler.GetAgentQuota, planLimitRequest(ws, http.MethodGet, "/api/agent-quota", nil)).
		Want(http.StatusOK).JSON(&out)
	return out
}

// An enforced gate reports its limit and the live agents the workspace uses.
// Archived and system agents take no slot, as they take none at creation.
func TestAgentQuotaEnforcedGate(t *testing.T) {
	requirePlanLimitDB(t)
	ws := planLimitWorkspace(t)
	runtime := dbfx.Runtime(t, "agent-quota-runtime", testutil.Cols{"workspace_id": ws})
	dbfx.Agent(t, "live-1", runtime, testutil.Cols{"workspace_id": ws})
	dbfx.Agent(t, "live-2", runtime, testutil.Cols{"workspace_id": ws})
	dbfx.Agent(t, "archived", runtime, testutil.Cols{"workspace_id": ws, "archived_at": testutil.Raw("now()")})
	dbfx.Agent(t, "system", runtime, testutil.Cols{"workspace_id": ws, "kind": "system", "system_key": "agent-quota-test"})
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateAgents: 3})

	got := getAgentQuota(t, ws)
	if got.Limit == nil || *got.Limit != 3 || got.Used != 2 {
		t.Fatalf("quota = %+v, want limit 3 used 2", got)
	}
}

// Without an enforced agents gate the limit is JSON null, and the usage is
// still reported.
func TestAgentQuotaNoGateHasNullLimit(t *testing.T) {
	requirePlanLimitDB(t)
	ws := planLimitWorkspace(t)
	runtime := dbfx.Runtime(t, "agent-quota-runtime", testutil.Cols{"workspace_id": ws})
	dbfx.Agent(t, "live", runtime, testutil.Cols{"workspace_id": ws})

	// A gate for another resource only: the agents gate is absent.
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateRuntimes: 5})
	resp := testutil.Call(t, testHandler.GetAgentQuota, planLimitRequest(ws, http.MethodGet, "/api/agent-quota", nil)).
		Want(http.StatusOK)
	var raw map[string]any
	resp.JSON(&raw)
	if v, ok := raw["limit"]; !ok || v != nil {
		t.Fatalf("body = %s, want \"limit\": null", resp.Text())
	}
	if used, _ := raw["used"].(float64); used != 1 {
		t.Fatalf("body = %s, want used 1", resp.Text())
	}
}

// A gate that is explicitly off (no provider decision) also yields null.
func TestAgentQuotaNoProviderHasNullLimit(t *testing.T) {
	requirePlanLimitDB(t)
	ws := planLimitWorkspace(t)
	prior := testHandler.Entitlements
	testHandler.Entitlements = nil
	t.Cleanup(func() { testHandler.Entitlements = prior })

	got := getAgentQuota(t, ws)
	if got.Limit != nil || got.Used != 0 {
		t.Fatalf("quota = %+v, want null limit and used 0", got)
	}
}
