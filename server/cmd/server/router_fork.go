package main

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/middleware"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// registerForkWorkspaceRoutes mounts the routes only this fork has, inside the
// workspace-scoped group of NewRouterWithOptions (router.go): auth, workspace rate limit and
// membership are already applied to r. Keeping them here means upstream edits to router.go
// do not conflict with them (docs/specs/upstream-sync/spec.md section 3.9).
// TestRouteTableMatchesGolden pins what is registered.
func registerForkWorkspaceRoutes(r chi.Router, h *handler.Handler, queries *db.Queries) {
	// Managed agents: the operator creates an
	// agent in a customer workspace. Answers 404 while the managed_agents flag is off.
	r.Post("/api/managed-agents", h.CreateManagedAgent)

	// Managed machine: ask the Fleet for the machine of this workspace. For a
	// person, not an agent. Answers 404 while the managed_machine flag is off.
	r.With(handler.RequireHumanActor).Post("/api/managed-machine/ensure", h.EnsureManagedMachine)

	// Installs a schema 2 flow of the catalog on a squad.
	r.Post("/api/squads/{id}/workflow/from-template", h.InstallFlowTemplate)

	// The plan's agent limit and the agents in use, read before installing a team.
	r.Get("/api/agent-quota", h.GetAgentQuota)

	// Company knowledge base. Status and one-time provisioning are for
	// human owners and admins. Reading, searching and writing drafts
	// are open to members and agents. Publish, discard and delete are
	// for human owners and admins: a person curates what becomes the
	// company's record.
	r.Route("/api/knowledge", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(handler.RequireHumanActor)
			r.Use(middleware.RequireWorkspaceRole(queries, "owner", "admin"))
			r.Get("/", h.GetKnowledge)
			r.Post("/enable", h.EnableKnowledge)
			r.Post("/documents/{id}/publish", h.PublishKnowledgeDocument)
			r.Post("/documents/{id}/discard", h.DiscardKnowledgeDocument)
			r.Delete("/documents/{id}", h.DeleteKnowledgeDocument)
			// Taxonomy and eval administration: owners and admins.
			r.Patch("/kinds/{key}", h.UpdateKnowledgeKind)
			r.Put("/policies", h.SetKnowledgePolicy)
			r.Delete("/policies", h.DeleteKnowledgePolicy)
			r.Post("/eval/runs", h.RunKnowledgeEval)
			r.Delete("/eval-cases/{id}", h.DeleteKnowledgeEvalCase)
			// Sources, restricted-base access, per-base LLM switches and
			// the model connection test (plan 10.11 to 10.13).
			r.Get("/sources", h.ListKnowledgeSources)
			r.Get("/bases/{key}/access", h.GetKnowledgeBaseAccess)
			r.Put("/bases/{key}/visibility", h.SetKnowledgeBaseVisibility)
			r.Put("/bases/{key}/access/{subject_type}/{subject_id}", h.PutKnowledgeGrant)
			r.Delete("/bases/{key}/access/{subject_type}/{subject_id}", h.DeleteKnowledgeGrant)
			r.Patch("/bases/{key}/settings", h.PatchKnowledgeBaseSettings)
			r.Post("/bases/{key}/wiki/generate", h.GenerateKnowledgeWiki)
			r.Post("/models/test", h.TestKnowledgeModels)
			r.Post("/owner-account/reveal", h.RevealKnowledgeOwnerPassword)
			// The repo-docs sync setting and a run now (plan 10.12).
			r.Get("/repo-sync", h.GetKnowledgeRepoSync)
			r.Put("/repo-sync", h.UpdateKnowledgeRepoSync)
			r.Post("/repo-sync/run", h.RunKnowledgeRepoSync)
		})
		// A person uploads a file and it is published at once: the
		// person is the curator. Agents are refused by RequireHumanActor.
		r.With(handler.RequireHumanActor).Post("/documents/upload", h.UploadKnowledgeDocument)
		r.Get("/bases", h.ListKnowledgeBases)
		r.Get("/bases/{key}/wiki", h.GetKnowledgeWiki)
		r.Get("/bases/{key}/wiki/pages", h.ListKnowledgeWikiPages)
		r.Get("/bases/{key}/wiki/pages/*", h.GetKnowledgeWikiPage)
		r.Get("/documents", h.ListKnowledgeDocuments)
		r.Post("/documents", h.CreateKnowledgeDocument)
		r.Patch("/documents/{id}/properties", h.UpdateKnowledgeDocumentProperties)
		r.Get("/collections", h.ListKnowledgeCollection)
		r.Post("/documents/{id}/review", h.ReviewKnowledgeDocument)
		r.Get("/search", h.SearchKnowledge)
		r.Get("/kinds", h.ListKnowledgeKinds)
		r.Get("/health", h.GetKnowledgeHealth)
		r.Get("/policies", h.ListKnowledgePolicies)
		r.Get("/eval-cases", h.ListKnowledgeEvalCases)
		r.Post("/eval-cases", h.CreateKnowledgeEvalCase)
		r.Get("/eval/runs", h.ListKnowledgeEvalRuns)
	})

	// Regulation registers (profession packs, spec 4.3): the rules a pack relies on, read by day. Answer 404 while
	// the profession_packs flag is off.
	r.Get("/api/regulations/{id}", h.GetRegulation)
	r.Get("/api/regulations/{id}/rows/{rowId}", h.GetRegulationRow)

	// Pipeline and initiatives (spec 3.1). Decisions on a stage gate go through
	// /api/proposals; the routes here move an initiative directly.
	r.Get("/api/pipelines", h.ListPipelines)
	r.Route("/api/initiatives", func(r chi.Router) {
		r.Get("/", h.ListInitiatives)
		r.Post("/", h.CreateInitiative)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", h.GetInitiative)
			r.Patch("/", h.UpdateInitiative)
			r.Post("/advance", h.AdvanceInitiative)
			r.Post("/attest", h.AttestInitiative)
			r.Post("/send-back", h.SendBackInitiative)
			r.Post("/shelve", h.ShelveInitiative)
			r.Post("/resume", h.ResumeInitiative)
			r.Post("/close", h.CloseInitiative)
			r.Post("/force", h.ForceInitiative)
			r.Post("/artifacts/{kind}/waive", h.WaiveInitiativeArtifact)
		})
	})

	// Metrics and goals (spec 4.1). Reads are for every member. A reading is
	// reported by a member or an agent, or by a member's token from outside
	// (source "webhook"); the report is rate-limited per workspace and metric.
	// Goals are written by the boss and admins; a squad's goal comes from a
	// goal proposal.
	r.Get("/api/metrics", h.ListMetrics)
	r.Get("/api/metrics/{key}/readings", h.ListMetricReadings)
	r.Post("/api/metrics/{key}/readings", h.ReportMetricReading)
	// Workspace metric tokens for outside feeds (spec 4.1). Minting and
	// revoking are for people, and for owners and admins.
	r.Route("/api/metric-tokens", func(r chi.Router) {
		r.Use(handler.RequireHumanActor)
		r.Get("/", h.ListMetricWebhookTokens)
		r.Post("/", h.CreateMetricWebhookToken)
		r.Delete("/{id}", h.RevokeMetricWebhookToken)
	})
	r.Route("/api/goals", func(r chi.Router) {
		r.Get("/", h.ListGoals)
		r.Post("/", h.CreateGoal)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", h.GetGoal)
			r.Patch("/", h.UpdateGoal)
			r.Delete("/", h.DeleteGoal)
			r.Post("/activate", h.ActivateGoal)
			r.Post("/status", h.SetGoalStatus)
			r.Put("/confidence", h.SetGoalConfidence)
		})
	})

	// Proposals: a squad's request for a decision by the boss. Decisions
	// are refused to agent actors inside the handler.
	r.Route("/api/proposals", func(r chi.Router) {
		r.Get("/", h.ListProposals)
		r.Post("/", h.CreateProposal)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", h.GetProposal)
			r.Get("/revisions", h.ListProposalRevisions)
			r.Post("/decision", h.DecideProposal)
			r.Post("/revision", h.ReviseProposal)
		})
	})
	// Publishing channels (Content Studio): the accounts an approved post goes out on.
	r.Route("/api/publish-channels", func(r chi.Router) {
		r.Get("/", h.ListPublishChannels)
		r.Post("/", h.CreatePublishChannel)
		// Workspace publishing keys. Static, so they win over the {id} routes below.
		r.Get("/settings", h.GetPublishSettings)
		r.Put("/settings", h.PutPublishSettings)
		r.Route("/{id}", func(r chi.Router) {
			r.Delete("/", h.DeletePublishChannel)
			r.Post("/connect", h.ConnectPublishChannel)
			r.Post("/check", h.CheckPublishChannel)
			r.Post("/dry-run", h.DryRunPublishChannel)
		})
	})
	// Research Lab source settings: the OpenAlex and Semantic Scholar keys. Members read what is
	// configured (never a key); owners and admins change it; members and agents fetch the keys to run
	// `delegora research`.
	r.Route("/api/research", func(r chi.Router) {
		r.Get("/settings", h.GetResearchSettings)
		r.Put("/settings", h.UpdateResearchSettings)
		r.Get("/credentials", h.GetResearchCredentials)
	})
	// Standing approvals (spec 4.4). Reads for members; creating and revoking
	// are for owners and admins, decided in the handler. Flat registrations,
	// as the company endpoints below are.
	r.Get("/api/approval-policies", h.ListApprovalPolicies)
	r.Post("/api/approval-policies", h.CreateApprovalPolicy)
	r.Post("/api/approval-policies/{id}/revoke", h.RevokeApprovalPolicy)
	r.Get("/api/approval-policies/{id}/auto-approvals", h.ListPolicyAutoApprovals)
	// Digital company: floors (owner/admin) and squad seats.
	// Flat registrations on purpose: other company endpoints (digest,
	// briefs) live under the same prefix, and a second r.Route on it
	// would panic at startup.
	r.Get("/api/company/floors", h.ListCompanyFloors)
	r.Post("/api/company/floors", h.CreateCompanyFloor)
	r.Put("/api/company/floors/{id}", h.UpdateCompanyFloor)
	r.Delete("/api/company/floors/{id}", h.DeleteCompanyFloor)
	r.Put("/api/company/seats", h.PutCompanySeats)
	// The Secretary's digest: facts about the company, any member.
	r.Get("/api/company/digest", h.GetCompanyDigest)
	// The org map: floors, chiefs, squads, leaders, members and open work. Any member.
	r.Get("/api/company/org-map", h.GetCompanyOrgMap)
	r.Get("/api/company/requests/{id}/usage", h.GetCompanyRequestUsage)
	// Floor chiefs (spec 4.8): one agent per floor publishes its brief. Reads
	// for members; changes for owners and admins, decided in the handler.
	r.Get("/api/company/floors/{id}/chief", h.GetFloorChief)
	r.Put("/api/company/floors/{id}/chief", h.SetFloorChief)
	r.Delete("/api/company/floors/{id}/chief", h.ClearFloorChief)
	// The digest source (auto, squads or floors) and the company pulse strip.
	r.Get("/api/company/digest-mode", h.GetDigestMode)
	r.Put("/api/company/digest-mode", h.SetDigestMode)
	// The weekly attention budget and this week's spend (durable spec 7.3, 7.5).
	r.Get("/api/company/attention", h.GetAttentionBudget)
	r.Put("/api/company/attention", h.SetAttentionBudget)
	r.Get("/api/company/attention/queued", h.ListQueuedAttention)
	r.Get("/api/company/pulse", h.GetCompanyPulse)
	// Company as code (spec 4.9): the structure as a document, and its import.
	r.Get("/api/company/export", h.ExportCompany)
	r.Post("/api/company/import", h.ImportCompany)
	// The Secretary setup and its readiness checklist (owner or admin).
	// Setup is idempotent: a second POST changes nothing.
	r.Get("/api/company/setup", h.GetCompanySetup)
	r.Post("/api/company/setup", h.SetupCompany)
	r.Post("/api/company/company-template/apply", h.ApplyCompanyTemplate)
	// Company controls (spec 4.5): the state and quiet hours. Reads for
	// members; changes for owners and admins, decided in the handler.
	r.Get("/api/company/company-state", h.GetCompanyState)
	r.Put("/api/company/company-state", h.SetCompanyState)
	r.Put("/api/company/quiet-hours", h.SetQuietHours)
	// The governance log (spec 4.5). Read-only: no route writes an entry.
	r.Get("/api/governance/events", h.ListGovernanceEvents)
	r.Get("/api/governance/events.csv", h.ExportGovernanceEvents)
	// Budgets (spec 4.2). Reads for members; writes are decided in the handler.
	r.Get("/api/budgets", h.ListBudgets)
	r.Post("/api/budgets", h.CreateBudget)
	r.Patch("/api/budgets/{id}", h.UpdateBudget)
	r.Post("/api/budgets/{id}/extend", h.ExtendBudget)
	r.Post("/api/budgets/{id}/release-holds", h.ReleaseBudgetHolds)
	r.Get("/api/budgets/{id}/periods", h.ListBudgetPeriods)
	r.Get("/api/budget-holds", h.ListBudgetHolds)
	// Scorecards and reviews (spec 4.6). Reads are limited to the owners,
	// admins and the subject's leader; POST /api/reviews is the reviewer's.
	r.Get("/api/scorecards", h.ListScorecards)
	r.Route("/api/reviews", func(r chi.Router) {
		r.Get("/", h.ListReviews)
		r.Post("/", h.CreateReview)
		r.Get("/{id}", h.GetReview)
	})
	// System health (spec 4.9): job lag, deliveries, WeKnora and the budget gate.
	r.Get("/api/governance/health", h.GetGovernanceHealth)
	// The caller's brief push to a chat app (plan 9.10). Member scope only:
	// the handler reads and writes the caller's own row and refuses agents.
	r.Get("/api/company/brief-push", h.GetBriefPushPreference)
	r.Put("/api/company/brief-push", h.UpdateBriefPushPreference)
	// The chats the caller can pick for that preference, with labels.
	r.Get("/api/company/brief-push/bindings", h.ListBriefPushBindings)
	// Briefs: the Secretary's reports to the boss. Who may publish is
	// decided in the handler (secretary agent or admin member).
	r.Route("/api/briefs", func(r chi.Router) {
		r.Get("/", h.ListBriefs)
		r.Post("/", h.CreateBrief)
		// The Secretary's accounted questions to squad leaders (daily cap).
		r.Post("/inquiries", h.AskBriefInquiry)
		// The boss's ratings of briefs (plan 9.12). The reads are the Secretary's
		// and an admin's; the rating itself is the caller's own.
		r.Get("/feedback/recent", h.ListBriefFeedbackRecent)
		r.Get("/feedback/summary", h.GetBriefFeedbackSummary)
		r.Get("/{id}", h.GetBrief)
		r.Get("/{id}/feedback", h.GetMyBriefFeedback)
		r.Post("/{id}/feedback", h.SubmitBriefFeedback)
	})

	// Skill / plugin hub sources and the import preview/commit flow.
	r.Route("/api/hub", func(r chi.Router) {
		r.Get("/sources", h.ListHubSources)
		r.Get("/items", h.ListHubItems)
		r.Route("/items/{kind}/{id}", func(r chi.Router) {
			r.Get("/", h.GetHubItem)
			r.Put("/files", h.SaveHubItemFile)
			r.Get("/bundle", h.GetHubItemBundle)
			r.Get("/bundle/download", h.DownloadHubItemBundle)
			r.Get("/update", h.GetHubItemUpdate)
			r.Get("/update/diff", h.GetHubItemUpdateDiff)
			r.Post("/update/apply", h.ApplyHubItemUpdate)
			r.Post("/fork", h.ForkHubItem)
		})
		r.Get("/activity", h.GetHubActivity)
		r.Get("/quota", h.GetHubQuota)
		r.Get("/export", h.ExportHubItems)
		r.Post("/import/preview", h.PreviewHubImport)
		r.Post("/import/commit", h.CommitHubImport)
		r.Post("/sources", h.CreateHubSource)
		r.Route("/sources/{id}", func(r chi.Router) {
			r.Patch("/", h.UpdateHubSource)
			r.Delete("/", h.DeleteHubSource)
			r.Post("/sync", h.SyncHubSource)
		})
		// Seat offers on the Hub (durable spec 13.3, F12). Reads are for workspace
		// members. Posting, closing and hiring from an offer are for owners and admins, as
		// a person. Applying (a candidate's application) files a hire proposal into the
		// offer's squad for any member or agent.
		r.Route("/seat-offers", func(r chi.Router) {
			r.Get("/", h.ListSeatOffers)
			r.Get("/{id}", h.GetSeatOffer)
			r.Post("/{id}/apply", h.ApplySeatOffer)
			r.Group(func(r chi.Router) {
				r.Use(handler.RequireHumanActor)
				r.Use(middleware.RequireWorkspaceRole(queries, "owner", "admin"))
				r.Post("/", h.CreateSeatOffer)
				r.Post("/{id}/close", h.CloseSeatOffer)
				r.Post("/{id}/hire", h.HireSeatOffer)
			})
		})
	})

	// Work outcomes, acceptance criteria and checks (durable spec 2.7). Reads are for
	// members and agents. A criterion is written by a member or an agent; a check is
	// recorded by a member, or by an agent through its verification task (the handler
	// refuses any other task). An override is for owners and admins, as a person.
	r.Get("/api/outcomes", h.ListWorkOutcomes)
	r.Get("/api/outcomes/summary", h.SummarizeWorkOutcomes)
	r.Get("/api/outcomes/{id}", h.GetWorkOutcome)
	r.Get("/api/outcomes/{id}/jury", h.ListOutcomeJuryPanels)
	r.Post("/api/outcomes/{id}/verifications", h.RecordOutcomeVerification)
	r.Post("/api/steps/verdict", h.RecordStepGate)
		r.Post("/api/lessons/bug-fix", h.RecordBugFixLesson)
	r.With(handler.RequireHumanActor).Post("/api/outcomes/{id}/override", h.OverrideOutcome)
	r.Get("/api/issues/{id}/outcome", h.GetIssueOutcome)
	r.Get("/api/issues/{id}/handover", h.GetIssueHandover)
	r.Get("/api/issues/{id}/criteria", h.ListIssueCriteria)
	r.Post("/api/issues/{id}/criteria", h.CreateIssueCriterion)
	r.Patch("/api/issues/{id}/criteria/{cid}", h.UpdateIssueCriterion)

	// The principal profile (durable spec 6.6, F5): a person's own profile, its traits and the
	// interview. Only a person consents, edits and deletes; the Secretary reads and adds learned
	// traits. The handlers refuse agents for the person-only routes. Flat registrations, as the
	// company endpoints above are.
	r.Get("/api/principal/profile", h.GetPrincipalProfile)
	r.With(handler.RequireHumanActor).Put("/api/principal/profile", h.EnablePrincipalProfile)
	r.With(handler.RequireHumanActor).Delete("/api/principal/profile", h.DeletePrincipalProfile)
	r.With(handler.RequireHumanActor).Post("/api/principal/profile/traits", h.AddPrincipalTrait)
	r.With(handler.RequireHumanActor).Patch("/api/principal/profile/traits/{id}", h.EditPrincipalTrait)
	r.With(handler.RequireHumanActor).Delete("/api/principal/profile/traits/{id}", h.RetirePrincipalTrait)
	r.Post("/api/principal/predictions", h.RecordPrincipalPrediction)
	r.Get("/api/principal/predictions", h.GetPrincipalPrediction)
	r.Get("/api/principal/evidence-candidates", h.ListPrincipalEvidenceCandidates)
	// Delegation by prediction (durable spec 6.5): the person turns a kind on or off, and reverts a
	// delegated decision within 72 hours.
	r.Get("/api/principal/delegations", h.GetPrincipalDelegations)
	r.With(handler.RequireHumanActor).Put("/api/principal/delegations", h.EnablePrincipalDelegation)
	r.With(handler.RequireHumanActor).Delete("/api/principal/delegations", h.DisablePrincipalDelegation)
	r.With(handler.RequireHumanActor).Post("/api/principal/decisions/{id}/revert", h.RevertDelegatedDecision)
	r.With(handler.RequireHumanActor).Get("/api/principal/interview", h.GetPrincipalInterview)
	r.With(handler.RequireHumanActor).Post("/api/principal/interview/answers", h.AnswerPrincipalInterview)

	// Track records and verification modes (durable spec 3.5). Reads are for members and
	// agents. Only an owner or an admin pins a mode, as a person.
	r.Get("/api/track-records", h.ListTrackRecords)
	r.Get("/api/agents/{id}/evolution", h.GetAgentEvolution)
	r.With(handler.RequireHumanActor).Put("/api/track-records/pin", h.PinTrackRecord)

	// The Reach Map (durable spec 11, F10). Reads are for members. Closing a gap opens an issue
	// for a squad, so only an owner or an admin does it, as a person. Both are behind durable_open.
	r.Get("/api/reach", h.GetReachMap)
	r.With(handler.RequireHumanActor, middleware.RequireWorkspaceRole(queries, "owner", "admin")).Post("/api/reach/gaps", h.CloseReachGap)

	// Track-record attestations (durable spec 13.2, F12). Issuing signs a person's record of an
	// agent, so only an owner or an admin does it, as a person.
	r.With(handler.RequireHumanActor, middleware.RequireWorkspaceRole(queries, "owner", "admin")).Post("/api/attestations/issue", h.IssueAttestation)
}

// registerForkTestRoutes mounts the profession-pack test route (handler/test_routes_packs_fork.go). The caller registers
// it only when DELEGORA_TEST_ROUTES=1 outside production, as it does the other test routes.
func registerForkTestRoutes(r chi.Router, h *handler.Handler) {
	r.Post("/api/test/regulations/publish", h.PublishRegulationsForTest)
}

// registerForkPublicRoutes mounts the attestation routes that need no session (durable spec 13.2):
// the published keys, and verification, which verifyLimit rate limits. It also sets the
// attestation service from the environment. The signing key is DELEGORA_ATTESTATION_KEY (D28); a
// missing key leaves issuing off and keeps the other routes working.
// registerForkWorkspaceByIDRoutes mounts the fork's routes under /api/workspaces/{id}, where the workspace comes from the
// URL. Credentials of members (profession packs, spec 7.1): members read and declare, owners and admins confirm and
// revoke; the handler decides those roles and refuses agents. Every route answers 404 while profession_packs is off.
func registerForkWorkspaceByIDRoutes(r chi.Router, h *handler.Handler, queries *db.Queries) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireWorkspaceMemberFromURL(queries, "id"))
		r.Get("/credentials", h.ListCredentials)
		r.Post("/credentials", h.DeclareCredential)
		r.Post("/credentials/{credentialId}/confirm", h.ConfirmCredential)
		r.Post("/credentials/{credentialId}/revoke", h.RevokeCredential)
	})
}

func registerForkPublicRoutes(r chi.Router, h *handler.Handler, queries *db.Queries, verifyLimit func(http.Handler) http.Handler) {
	h.SetAttestations(newAttestationServiceFromEnv(queries))
	r.Get(service.AttestationKeysPath, h.GetAttestationKeys)
	r.With(verifyLimit).Post("/api/attestations/verify", h.VerifyAttestation)
	registerForkZaloPublicRoutes(r, h) // router_zalo_fork.go
}

// newAttestationServiceFromEnv reads the signing key, the retired keys, and the public host, which
// is the host of FRONTEND_ORIGIN: the name every attestation gives as its issuer.
func newAttestationServiceFromEnv(queries *db.Queries) *service.AttestationService {
	svc := &service.AttestationService{Queries: queries}
	if u, err := url.Parse(strings.TrimSpace(os.Getenv("FRONTEND_ORIGIN"))); err == nil {
		svc.Host = u.Hostname()
	}
	key, err := service.AttestationKeyFromEnv()
	switch {
	case errors.Is(err, service.ErrAttestationDisabled):
	case err != nil:
		slog.Error("attestation: the signing key is malformed; issuing is off", "error", err)
	default:
		svc.Key = key
	}
	retired, err := service.RetiredKeysFromEnv(os.Getenv(service.AttestationRetiredKeysEnv))
	if err != nil {
		slog.Error("attestation: retired keys are malformed; they are not published", "error", err)
	}
	svc.Retired = retired
	return svc
}

// registerDurableSeatRoutes mounts an agent's seat dossier (durable spec 9.2). Reads and writes
// go by the caller: the seat's own agent, or a member. Only a member retires a member's entry.
func registerDurableSeatRoutes(r chi.Router, h *handler.Handler) {
	r.Get("/dossier", h.ListSeatDossier)
	r.Post("/dossier", h.AddSeatDossierEntries)
	r.Post("/dossier/{entryId}/retire", h.RetireSeatDossierEntry)
	// A shadow run is a person's decision to try a model on a seat (durable spec 9.4): the
	// estimate is read by any member, the start is a person's request.
	r.Get("/shadow", h.ListSeatShadowRuns)
	r.Get("/shadow/estimate", h.GetShadowEstimate)
	r.With(handler.RequireHumanActor).Post("/shadow", h.StartShadowRun)
	// The scaffolding sunset (durable spec 10.3): members read a seat's necessity tests, and a
	// person starts one on a skill the seat holds.
	r.Get("/necessity", h.ListNecessityTests)
	r.With(handler.RequireHumanActor).Post("/necessity", h.StartNecessityTest)
}

// registerDurableSquadEnvelopeRoutes mounts a squad's autonomy envelope (durable spec 3.5).
// Reads are for members; only an owner or an admin, as a person, writes it.
func registerDurableSquadEnvelopeRoutes(r chi.Router, h *handler.Handler) {
	r.Get("/autonomy/envelope", h.GetSquadEnvelope)
	r.With(handler.RequireHumanActor).Put("/autonomy/envelope", h.SetSquadEnvelope)
	r.With(handler.RequireHumanActor).Delete("/autonomy/envelope", h.ClearSquadEnvelope)
}

func registerDurableEffectRoutes(r chi.Router, h *handler.Handler) {
	// The effect log and declared actions (durable spec 4.4, 4.5, 4.6).
	r.Route("/api/effects", func(r chi.Router) {
		r.Get("/", h.ListEffects)
		r.Post("/declare", h.DeclareEffect)
		r.With(handler.RequireHumanActor).Post("/{id}/undo", h.UndoEffect)
		r.Get("/policy", h.GetEffectPolicy)
		r.With(handler.RequireHumanActor).Put("/policy", h.SaveEffectPolicy)
	})
	// Rehearsed actions awaiting a decision (durable spec 5.3).
	r.Route("/api/intents", func(r chi.Router) {
		r.Get("/", h.ListIntents)
		r.With(handler.RequireHumanActor).Post("/approve-batch", h.ApproveIntentBatch)
		r.With(handler.RequireHumanActor).Post("/{id}/approve", h.ApproveIntent)
		r.With(handler.RequireHumanActor).Post("/{id}/reject", h.RejectIntent)
		r.Post("/{id}/approve-from-comment", h.ApproveIntentFromComment)
	})
}
