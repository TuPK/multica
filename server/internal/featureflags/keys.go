package featureflags

import (
	"context"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

const (
	// BillingWorkspaceSubscriptions gates the workspace-scoped entitlement,
	// Stripe Checkout, seat reconcile, and Billing Portal proxy surface. It is
	// deliberately off by default so the main repository can ship before the
	// managed cloud enables its matching billing.subscriptions capability.
	BillingWorkspaceSubscriptions = "billing_workspace_subscriptions"
	// ComposioMCPApps gates the Composio app management UI and — together with
	// the MUL-3963 permission_mode / invocation_targets access model it depends
	// on — the aligned Private / Public-to picker in the agent create flow.
	// The access model exists to gate Composio sharing, so the two ship on the
	// same switch.
	ComposioMCPApps = "composio_mcp_apps"
	// PluginsV1 gates the user-facing Plugin catalog and lifecycle management
	// APIs while the first product slice is dogfooded. It deliberately does not
	// gate pinned Task/Run execution: disabling discovery and management must not
	// mutate an immutable execution manifest that is already in flight.
	PluginsV1 = "plugins_v1"
	// TriageV1 gates the Triage inbox (MUL-7189): creating issues into Triage,
	// triage runs, and the Triage page. It is a GLOBAL switch — per-workspace
	// targeting has no production wiring — which is enough because a
	// workspace with no triager configured and no Triage issues sees nothing
	// either way. Turning it off stops new intake and triage runs but leaves
	// existing Triage issues workable.
	TriageV1 = "triage_v1"
	// LocalSearchIndex gates the sync endpoints behind Web/Desktop local search
	// (MUL-7754). On by default. Turning it off (FF_LOCAL_SEARCH_INDEX=off)
	// makes those endpoints answer 404, so clients stop syncing and search
	// through the server again without a client release.
	LocalSearchIndex = "local_search_index"
	// FlowEngine gates the enforced squad workflow engine (tier 1): the guards on
	// writes to a request or a task on a flow, and the flow API. On by default,
	// and it only has an effect on a workflow that has a flow_config. Turning it
	// off (FF_FLOW_ENGINE=off) makes the guards and the API step aside, so a flow
	// workflow behaves like an ordinary one.
	FlowEngine = "flow_engine"

	// FlowRunner gates the background runner of the flow engine (tier 2): it advances a
	// request on a flow workflow whose flow_auto is on. Default off.
	FlowRunner = "flow_runner"

	// FlowAuthoring gates the routes that draft, check, simulate and publish a flow workflow
	// (FF_FLOW_AUTHORING). Default off: the routes answer 404 flow_authoring_disabled, and
	// the versions already published and the requests running on them are not touched.
	FlowAuthoring = "flow_authoring"
	// FlowGraphV2 gates writing a flow document of schema 2: import, publish, and creating
	// one through the API (FF_FLOW_GRAPH_V2). Default off. It does not steer the engine,
	// which reads schema 1 and schema 2 alike; it only stops new documents from being made.
	FlowGraphV2 = "flow_graph_v2"
	// FlowPacks gates the routes that preview and commit a pack of skills and agents
	// (FF_FLOW_PACKS). Default off: the routes answer 404 flow_authoring_disabled, and the
	// squads, agents and skills already imported are not touched.
	FlowPacks = "flow_packs"
	// DocsV1 gates workspace Docs (MUL-8370) while it is still being tested:
	// the /api/docs and /api/doc-folders APIs, the Web/Desktop entry points,
	// and the doc lines in the agent brief. Off by default so a release can
	// ship the code without launching the feature; FF_DOCS_V1=true turns it on
	// for a deployment. It is a GLOBAL switch. Turning it off leaves existing
	// doc rows untouched — they simply become unreachable until it is back on.
	DocsV1 = "docs_v1"
	// SimpleMode gates the simplified interface for teachers and real-estate
	// agents (docs/specs/non-tech-experience). Off by default; FF_SIMPLE_MODE=true
	// turns it on for a deployment. It is a GLOBAL switch. While it is off every
	// user is shown the full interface; the stored ui_mode is left as it is.
	SimpleMode = "simple_mode"
	// IssueDescriptionLive lets people and agents edit an issue's description
	// together in real time (MUL-9778), on the collaboration service Docs use.
	// Off by default; FF_ISSUE_DESCRIPTION_LIVE=true turns it on where that
	// service is configured. It is a GLOBAL switch. Turning it off sends
	// editors back to saving through the API; sessions already open still
	// save what was typed.
	IssueDescriptionLive = "issue_description_live"
	// DashboardHistory365d offers the 365-day range on the workspace dashboard
	// (MUL-9490). On by default; FF_DASHBOARD_HISTORY_365D=off hides the range
	// again if the year-long dashboard queries turn out too slow for a
	// deployment. It only hides the range in the client; the plan's history
	// limit is enforced on the server either way. Clients treat a missing key
	// as off, so a newer client never offers 365 days to a server that would
	// read days=371 as the default 30.
	DashboardHistory365d = "dashboard_history_365d"
	// ManagedAgents gates the operator route that creates an agent in a customer
	// workspace. Default off. While it is off the route answers 404 and no managed
	// row is written. Rows that exist are enforced whatever the flag says: the
	// member-facing redaction and the write gate follow the row, as the enqueue
	// trigger does.
	ManagedAgents = "managed_agents"
	// ManagedAgentsMetering gates the per-task charge and the monthly fee of
	// metered managed agents. Default off, so a free phase runs without writing
	// charges. The platform reads it from FF_MANAGED_AGENTS_METERING.
	ManagedAgentsMetering = "managed_agents_metering"
	// ManagedMachine gates POST /api/managed-machine/ensure, which asks the Fleet
	// for the machine of a workspace. Default off: the route answers 404 and the
	// server asks for nothing. A node that exists is not touched, and the
	// runtime it registered stays registered.
	ManagedMachine = "managed_machine"
	// ZaloChannel gates the Zalo chat channel: installing a workspace's Zalo bot,
	// listing and removing it, and redeeming the account-link token. Default off:
	// the routes answer 404 and nothing is sent. It also needs
	// DELEGORA_ZALO_SECRET_KEY; without that key the routes are not registered.
	ZaloChannel = "zalo_channel"
	// agentBuilderCompat is no longer a release flag. Keep publishing the key
	// as enabled so installed desktop clients that still gate the AI creation
	// entry on this config decision receive the permanently enabled behavior.
	agentBuilderCompat = "agents_agent_builder"
	// agentSkillTogglesCompat is no longer a release flag. Keep publishing the
	// key as enabled so installed v0.4.0 desktop clients, which still gate the
	// switch on this config decision, receive the permanently enabled behavior.
	agentSkillTogglesCompat = "agents_skill_toggles"
	// resourceLabelsCompat is no longer a release flag. Keep publishing the key
	// as enabled for installed desktop clients from v0.4.0 through at least
	// v0.4.15, every release shipped before this change. Unlike the skill-toggle
	// gate above, which was removed client-side in v0.4.1, the resource-label
	// gate remained in every such client and fails closed (default false) if
	// the key stops being published.
	resourceLabelsCompat = "settings_resource_labels"
	// projectWorkflowsCompat keeps workflow UI available in installed desktop
	// clients that still gate it on this config decision and default to false.
	projectWorkflowsCompat = "project_workflows_v1"
)

var frontendPublicFlags = append([]string{
	BillingWorkspaceSubscriptions,
	ComposioMCPApps,
	PluginsV1,
	DocsV1,
	SimpleMode,
}, durableFrontendFlags...)

func BillingWorkspaceSubscriptionsEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, BillingWorkspaceSubscriptions, false)
}

func ComposioMCPAppsEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ComposioMCPApps, false)
}

func PluginsV1Enabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, PluginsV1, false)
}

func TriageV1Enabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, TriageV1, false)
}

func LocalSearchIndexEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, LocalSearchIndex, true)
}

func FlowRunnerEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, FlowRunner, false)
}

func FlowEngineEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, FlowEngine, true)
}

func FlowAuthoringEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, FlowAuthoring, false)
}

func FlowPacksEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, FlowPacks, false)
}

func FlowGraphV2Enabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, FlowGraphV2, false)
}

func DocsV1Enabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, DocsV1, false)
}

func SimpleModeEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, SimpleMode, false)
}

func IssueDescriptionLiveEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, IssueDescriptionLive, false)
}

func DashboardHistory365dEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, DashboardHistory365d, true)
}

func ManagedAgentsEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ManagedAgents, false)
}

func ManagedAgentsMeteringEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ManagedAgentsMetering, false)
}

func EvaluateFrontendPublicFlags(ctx context.Context, flags *featureflag.Service) map[string]bool {
	out := make(map[string]bool, len(frontendPublicFlags)+5)
	for _, key := range frontendPublicFlags {
		out[key] = flags.IsEnabled(ctx, key, false)
	}
	applyDurableFrontendDependencies(ctx, flags, out) // fork hook: keys_fork.go
	out[DashboardHistory365d] = DashboardHistory365dEnabled(ctx, flags)
	out[agentBuilderCompat] = true
	out[agentSkillTogglesCompat] = true
	out[resourceLabelsCompat] = true
	out[projectWorkflowsCompat] = true
	return out
}
