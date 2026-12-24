package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/knowledge"
	"github.com/TuPK/multica/server/internal/util"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// KnowledgeMCPServerName is the name of the read-only MCP endpoint in WeKnora
// and of its entry in the workspace MCP library.
const KnowledgeMCPServerName = "company-read"

// Knowledge states reported by Status. The first three mirror
// workspace_knowledge.state; the others describe what the row cannot.
const (
	KnowledgeStateDisabled     = "disabled"
	KnowledgeStateProvisioning = "provisioning"
	KnowledgeStateReady        = "ready"
	KnowledgeStateFailed       = "failed"
	// KnowledgeStateOffline means the workspace enabled knowledge but the
	// sidecar does not answer. Nothing else in the product depends on it.
	KnowledgeStateOffline = "offline"
)

var (
	// ErrKnowledgeNotOffered means this deployment has no knowledge sidecar
	// configured, or cannot protect the workspace key at rest.
	ErrKnowledgeNotOffered = errors.New("knowledge is not offered on this deployment")
	// ErrKnowledgeBusy means another request is provisioning the workspace.
	ErrKnowledgeBusy = errors.New("knowledge provisioning is already running for this workspace")
)

// defaultKnowledgeBases are created when knowledge is enabled. Keys are stable
// identifiers; names are editable afterwards.
var defaultKnowledgeBases = []struct{ Key, Name, Description string }{
	{"company", "Company", "Charter, policies, brand voice, org and roles, glossary, standing rules."},
	{"market", "Market", "Market research, competitor profiles, customer voice, reading lists."},
	{"product", "Product", "PRDs, specs, roadmap, analyses, user research."},
	{"engineering", "Engineering", "Architecture decisions, runbooks, post-mortems."},
	{"decisions", "Decisions", "Every proposal decision with its note, and the archive of briefs."},
	{KnowledgeVentureBaseKey, "Ventures", "Every initiative's documents, one folder per initiative."},
	{KnowledgeSalesBaseKey, "Sales", "Sales lanes, accounts, outreach drafts, opportunities, lessons and sources."},
	{LessonsKnowledgeKey, "Lessons", "What agents learned from work that did not pass, one entry per kind of failure."},
	{LibraryKnowledgeKey, "Library", "Documents uploaded by people. An upload lands here unless it names another base."},
}

// knowledgeDB is the part of *pgxpool.Pool the service needs: a transaction
// for the agent assignment and a dedicated connection for the per-workspace
// provisioning lock.
type knowledgeDB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Acquire(ctx context.Context) (*pgxpool.Conn, error)
}

// KnowledgeService provisions and reports on a workspace's knowledge base.
// Client and Box are nil when the deployment does not offer knowledge.
type KnowledgeService struct {
	Queries *db.Queries
	DB      knowledgeDB
	Client  knowledge.Knowledge
	Box     *secretbox.Box
	// WikiMaxBases caps the bases with Wiki on; zero means the default.
	WikiMaxBases int
	// Embedding is the model created in each tenant before any knowledge base.
	Embedding knowledge.EmbeddingModelSpec
	// UIURL is the WeKnora web UI, for the "Open in WeKnora" link.
	UIURL string
	// PingTimeout bounds the reachability check Status makes. Default 2s.
	PingTimeout time.Duration
	// McpLibrary stores the read endpoints in the workspace MCP library.
	McpLibrary McpLibraryWriter
	// Governance records automatic publishes. Nil means the governance log
	// (NewAutoPublishGovernance).
	Governance GovernanceRecorder
	// LLM is the chat, rerank and vision endpoint WeKnora uses. Nil or empty
	// means no model is registered and Wiki and summaries stay off.
	LLM *KnowledgeLLM
	// UploadMaxBytes caps one uploaded file. Zero means DefaultKnowledgeUploadMaxBytes.
	UploadMaxBytes int64
	// Initiatives takes a published document into its initiative's checklist.
	// Nil leaves initiatives out of knowledge writes.
	Initiatives InitiativeArtifacts
	// Issues files the Librarian's review requests. The freshness review needs it.
	Issues *IssueService
	// RepoDocs reads a repository's docs directory for the repo-docs sync. Nil
	// means the git client in knowledge_repo_sync.go.
	RepoDocs RepoDocsSource
}

// InitiativeArtifacts is what a published document reaches when it names an
// initiative. The initiative service implements it.
type InitiativeArtifacts interface {
	LinkArtifact(ctx context.Context, ws, initiativeID, linkID pgtype.UUID, kind string, actor InitiativeActor) (bool, error)
}

// KnowledgeBaseView is one knowledge base as the API reports it.
type KnowledgeBaseView struct {
	ID         string `json:"id"`
	Key        string `json:"key"`
	Name       string `json:"name"`
	Visibility string `json:"visibility"`
	Position   int32  `json:"position"`
	// WikiEnabled and SummariesEnabled are the LLM-backed switches (plan 10.11).
	WikiEnabled      bool `json:"wiki_enabled"`
	SummariesEnabled bool `json:"summaries_enabled"`
	// ProjectID and ProjectTitle name the project a project base belongs to;
	// both are empty for the company's own bases.
	ProjectID    string `json:"project_id"`
	ProjectTitle string `json:"project_title"`
}

// KnowledgeStatus is a workspace's knowledge state.
type KnowledgeStatus struct {
	// Offered is false when the deployment has no sidecar (or no key to seal
	// workspace keys with); nothing else in the status is meaningful then.
	Offered bool `json:"offered"`
	// Reason says why Offered is false: "not_configured" or "secret_key_missing".
	Reason         string              `json:"reason,omitempty"`
	Enabled        bool                `json:"enabled"`
	State          string              `json:"state"`
	KnowledgeBases []KnowledgeBaseView `json:"knowledge_bases"`
	UIURL          string              `json:"ui_url,omitempty"`
}

// offeredReason reports whether this deployment can enable knowledge at all.
func (s *KnowledgeService) offeredReason() (bool, string) {
	switch {
	case s == nil || s.Client == nil:
		return false, "not_configured"
	case s.Box == nil:
		return false, "secret_key_missing"
	}
	return true, ""
}

// Status reports the workspace's knowledge state. It never fails because the
// sidecar is down: that is the "offline" state.
func (s *KnowledgeService) Status(ctx context.Context, workspaceID pgtype.UUID) (KnowledgeStatus, error) {
	out := KnowledgeStatus{State: KnowledgeStateDisabled, KnowledgeBases: []KnowledgeBaseView{}}
	ok, reason := s.offeredReason()
	if !ok {
		out.Reason = reason
		return out, nil
	}
	out.Offered = true
	out.UIURL = s.UIURL

	row, err := s.Queries.GetWorkspaceKnowledge(ctx, workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("load workspace knowledge: %w", err)
	}
	out.Enabled = true
	out.State = row.State

	bases, err := s.Queries.ListKnowledgeBases(ctx, workspaceID)
	if err != nil {
		return out, fmt.Errorf("list knowledge bases: %w", err)
	}
	projects := map[string]db.Project{}
	if list, err := s.Queries.ListProjects(ctx, db.ListProjectsParams{WorkspaceID: workspaceID}); err == nil {
		for _, p := range list {
			projects[ProjectBaseKey(p.ID)] = p
		}
	}
	for _, b := range bases {
		view := KnowledgeBaseView{
			ID: util.UUIDToString(b.ID), Key: b.Key, Name: b.Name, Visibility: b.Visibility, Position: b.Position,
			WikiEnabled: b.WikiEnabled, SummariesEnabled: b.SummariesEnabled,
		}
		if p, ok := projects[b.Key]; ok {
			view.ProjectID, view.ProjectTitle, view.Name = util.UUIDToString(p.ID), p.Title, p.Title
		}
		out.KnowledgeBases = append(out.KnowledgeBases, view)
	}

	timeout := s.PingTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := s.Client.Ping(pingCtx); err != nil {
		out.State = KnowledgeStateOffline
	}
	return out, nil
}

// Enable provisions knowledge for the workspace. It is idempotent and
// resumable: every step first looks for what an earlier attempt left behind,
// in the database and in WeKnora, and a failure leaves the workspace in the
// "failed" state so the next call picks up where this one stopped.
//
// actorID is the member who asked; it is recorded as the creator of the
// library entry.
func (s *KnowledgeService) Enable(ctx context.Context, workspaceID, actorID pgtype.UUID) (KnowledgeStatus, error) {
	if ok, _ := s.offeredReason(); !ok {
		return KnowledgeStatus{}, ErrKnowledgeNotOffered
	}
	release, err := s.lock(ctx, workspaceID)
	if err != nil {
		return KnowledgeStatus{}, err
	}
	defer release()

	apiKey, err := s.ensureTenantAndKey(ctx, workspaceID)
	if err != nil {
		return KnowledgeStatus{}, err
	}
	// From here a row exists, so a failure is recorded on it.
	if err := s.provision(ctx, workspaceID, actorID, s.Client.Workspace(apiKey)); err != nil {
		s.markFailed(workspaceID)
		return KnowledgeStatus{}, err
	}
	if err := s.SeedKnowledgeKinds(ctx, workspaceID); err != nil {
		s.markFailed(workspaceID)
		return KnowledgeStatus{}, err
	}
	if err := s.seedDefaultPublishModes(ctx, workspaceID, actorID); err != nil {
		s.markFailed(workspaceID)
		return KnowledgeStatus{}, err
	}
	s.ensureOwnerAccountLogged(ctx, workspaceID, actorID)
	if _, err := s.Queries.SetWorkspaceKnowledgeState(ctx, db.SetWorkspaceKnowledgeStateParams{WorkspaceID: workspaceID, State: KnowledgeStateReady}); err != nil {
		return KnowledgeStatus{}, fmt.Errorf("mark knowledge ready: %w", err)
	}
	return s.Status(ctx, workspaceID)
}

// lock takes the per-workspace provisioning lock on a dedicated connection.
// Two concurrent Enable calls would otherwise both create a WeKnora tenant.
func (s *KnowledgeService) lock(ctx context.Context, workspaceID pgtype.UUID) (func(), error) {
	conn, err := s.DB.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire connection: %w", err)
	}
	key := util.UUIDToString(workspaceID)
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 2201))`, key).Scan(&got); err != nil {
		conn.Release()
		return nil, fmt.Errorf("take provisioning lock: %w", err)
	}
	if !got {
		conn.Release()
		return nil, ErrKnowledgeBusy
	}
	return func() {
		// A fresh context: the request's may already be cancelled, and an
		// unreleased session lock would outlive the pooled connection.
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var released bool
		if err := conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1, 2201))`, key).Scan(&released); err != nil || !released {
			slog.Warn("knowledge: release provisioning lock failed; dropping the connection", "error", err)
			_ = conn.Conn().Close(unlockCtx)
		}
		conn.Release()
	}, nil
}

func (s *KnowledgeService) markFailed(workspaceID pgtype.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.Queries.SetWorkspaceKnowledgeState(ctx, db.SetWorkspaceKnowledgeStateParams{WorkspaceID: workspaceID, State: KnowledgeStateFailed}); err != nil {
		slog.Warn("knowledge: could not record failed state", "workspace_id", util.UUIDToString(workspaceID), "error", err)
	}
}

// tenantName is how a retry finds the tenant a crashed attempt created.
func tenantName(workspaceID pgtype.UUID) string { return "delegora-" + util.UUIDToString(workspaceID) }

// ensureTenantAndKey returns the workspace API key, creating the tenant and
// minting the key on first use. The sealed key and tenant id are stored in one
// insert, so the row exists only when both do.
func (s *KnowledgeService) ensureTenantAndKey(ctx context.Context, workspaceID pgtype.UUID) (string, error) {
	row, err := s.Queries.GetWorkspaceKnowledge(ctx, workspaceID)
	switch {
	case err == nil:
		key, err := s.Box.Open(row.ApiKeyCiphertext)
		if err != nil {
			return "", fmt.Errorf("open workspace knowledge key (was DELEGORA_KNOWLEDGE_SECRET_KEY changed?): %w", err)
		}
		if row.State != KnowledgeStateReady {
			if _, err := s.Queries.SetWorkspaceKnowledgeState(ctx, db.SetWorkspaceKnowledgeStateParams{WorkspaceID: workspaceID, State: KnowledgeStateProvisioning}); err != nil {
				return "", fmt.Errorf("mark provisioning: %w", err)
			}
		}
		return string(key), nil
	case !errors.Is(err, pgx.ErrNoRows):
		return "", fmt.Errorf("load workspace knowledge: %w", err)
	}

	tenant, err := s.Client.EnsureTenant(ctx, tenantName(workspaceID), "Delegora workspace "+util.UUIDToString(workspaceID))
	if err != nil {
		return "", fmt.Errorf("create knowledge tenant: %w", err)
	}
	token, err := s.Client.CreateWorkspaceKey(ctx, tenant.ID, "delegora")
	if err != nil {
		return "", fmt.Errorf("create knowledge workspace key: %w", err)
	}
	sealed, err := s.Box.Seal([]byte(token))
	if err != nil {
		return "", fmt.Errorf("seal workspace key: %w", err)
	}
	if _, err := s.Queries.CreateWorkspaceKnowledge(ctx, db.CreateWorkspaceKnowledgeParams{
		WorkspaceID: workspaceID, WeknoraTenantID: tenant.ID, ApiKeyCiphertext: sealed,
	}); err != nil {
		return "", fmt.Errorf("store workspace knowledge: %w", err)
	}
	return token, nil
}

func (s *KnowledgeService) provision(ctx context.Context, workspaceID, actorID pgtype.UUID, ws knowledge.Workspace) error {
	// The embedding model is chosen once, before any knowledge base: WeKnora
	// fixes a base's vector store at creation.
	model, err := ws.EnsureEmbeddingModel(ctx, s.Embedding)
	if err != nil {
		return fmt.Errorf("ensure embedding model: %w", err)
	}
	if err := s.ensureKnowledgeBases(ctx, workspaceID, ws, model.ID); err != nil {
		return err
	}
	// Degradable: a model that will not register leaves knowledge ready without
	// summaries or Wiki, and the connection test says why.
	if err := s.provisionLLM(ctx, workspaceID, ws); err != nil {
		slog.Warn("knowledge: models not fully registered", "workspace_id", util.UUIDToString(workspaceID), "error", err)
	}
	serverID, err := s.ensureMCPServer(ctx, workspaceID, actorID, ws)
	if err != nil {
		return err
	}
	return s.assignToLiveAgents(ctx, workspaceID, serverID)
}

func (s *KnowledgeService) ensureKnowledgeBases(ctx context.Context, workspaceID pgtype.UUID, ws knowledge.Workspace, modelID string) error {
	local, err := s.Queries.ListKnowledgeBases(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("list knowledge bases: %w", err)
	}
	have := map[string]bool{}
	for _, b := range local {
		have[b.Key] = true
	}
	var remote []knowledge.KnowledgeBase
	remoteLoaded := false
	for i, def := range defaultKnowledgeBases {
		if have[def.Key] {
			continue
		}
		if !remoteLoaded {
			if remote, err = ws.ListKnowledgeBases(ctx); err != nil {
				return fmt.Errorf("list remote knowledge bases: %w", err)
			}
			remoteLoaded = true
		}
		if err := s.createOrAdoptBase(ctx, workspaceID, ws, modelID, def.Key, def.Name, def.Description, int32(i), remote); err != nil {
			return err
		}
	}
	return nil
}

// createOrAdoptBase creates the WeKnora base and records it in Delegora. A crash
// between those two steps leaves a base WeKnora knows and Delegora does not, so
// a base of the same name in remote is adopted rather than duplicated.
func (s *KnowledgeService) createOrAdoptBase(ctx context.Context, workspaceID pgtype.UUID, ws knowledge.Workspace, modelID, key, name, description string, position int32, remote []knowledge.KnowledgeBase) error {
	kbID := ""
	for _, r := range remote {
		if r.Name == name {
			kbID = r.ID
			break
		}
	}
	if kbID == "" {
		created, err := ws.CreateKnowledgeBase(ctx, knowledge.KnowledgeBaseSpec{Name: name, Description: description, EmbeddingModelID: modelID})
		if err != nil {
			return fmt.Errorf("create knowledge base %q: %w", key, err)
		}
		kbID = created.ID
	}
	if _, err := s.Queries.CreateKnowledgeBase(ctx, db.CreateKnowledgeBaseParams{
		WorkspaceID: workspaceID, WeknoraKbID: kbID, Key: key, Name: name, Visibility: "workspace", Position: position,
	}); err != nil {
		return fmt.Errorf("record knowledge base %q: %w", key, err)
	}
	return nil
}

// workspaceVisibleKBIDs are the WeKnora ids company-read may read. Restricted
// bases are left out: they get their own endpoint.
func (s *KnowledgeService) workspaceVisibleKBIDs(ctx context.Context, workspaceID pgtype.UUID) ([]string, error) {
	bases, err := s.Queries.ListKnowledgeBases(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list knowledge bases: %w", err)
	}
	var ids []string
	for _, b := range bases {
		if b.Visibility == "workspace" {
			ids = append(ids, b.WeknoraKbID)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// libraryConfig is the MCP library entry for the endpoint: the remote shape
// every runtime already understands, with the token as a bearer header.
// refreshLibraryURL rewrites an existing library entry whose URL is no longer the
// one agents should use, such as an entry written before KNOWLEDGE_PUBLIC_URL was
// set. The new config needs the endpoint token, which WeKnora shows only when an
// endpoint is created or rotated, so the token is rotated as well.
func (s *KnowledgeService) refreshLibraryURL(ctx context.Context, workspaceID, entryID pgtype.UUID, name string, ws knowledge.Workspace, endpoint knowledge.MCPEndpoint) error {
	if s.McpLibrary == nil {
		return errors.New("mcp library entry writer is not configured")
	}
	current, err := s.McpLibrary.McpLibraryEntryURL(ctx, workspaceID, name)
	if err != nil {
		return fmt.Errorf("read mcp library entry: %w", err)
	}
	if current == s.Client.MCPURL(endpoint.ID) {
		return nil
	}
	rotated, err := ws.RotateMCPEndpointToken(ctx, endpoint.ID)
	if err != nil {
		return fmt.Errorf("rotate mcp endpoint token: %w", err)
	}
	cfg, err := s.libraryConfig(endpoint.ID, rotated.Token)
	if err != nil {
		return fmt.Errorf("encode mcp library entry: %w", err)
	}
	if err := s.McpLibrary.ReplaceMcpLibraryConfig(ctx, workspaceID, entryID, cfg); err != nil {
		return fmt.Errorf("replace mcp library entry: %w", err)
	}
	return nil
}

func (s *KnowledgeService) libraryConfig(endpointID, token string) ([]byte, error) {
	return json.Marshal(map[string]any{
		"type":    "http",
		"url":     s.Client.MCPURL(endpointID),
		"headers": map[string]string{"Authorization": "Bearer " + token},
	})
}

func sameStrings(a, b []string) bool {
	a, b = append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ensureMCPServer makes sure the read-only endpoint exists in WeKnora and in
// the workspace MCP library, and returns the library entry's id.
//
// WeKnora shows an endpoint's token once. If the endpoint exists but the
// library entry does not (a crash between the two), the token is gone, so it
// is rotated, which is safe because nothing else holds it.
func (s *KnowledgeService) ensureMCPServer(ctx context.Context, workspaceID, actorID pgtype.UUID, ws knowledge.Workspace) (pgtype.UUID, error) {
	kbIDs, err := s.workspaceVisibleKBIDs(ctx, workspaceID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if len(kbIDs) == 0 {
		return pgtype.UUID{}, errors.New("no workspace-visible knowledge bases to publish")
	}
	return s.ensureReadEndpoint(ctx, workspaceID, actorID, ws, KnowledgeMCPServerName, "Read-only company knowledge for Delegora agents", kbIDs)
}

// ensureReadEndpoint makes sure a read-only endpoint over kbIDs exists in WeKnora
// and in the workspace MCP library under name, and returns the library entry's
// id. It serves the company-read endpoint and one endpoint per restricted base.
func (s *KnowledgeService) ensureReadEndpoint(ctx context.Context, workspaceID, actorID pgtype.UUID, ws knowledge.Workspace, name, description string, kbIDs []string) (pgtype.UUID, error) {
	endpoints, err := ws.ListMCPEndpoints(ctx)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("list mcp endpoints: %w", err)
	}
	var endpoint *knowledge.MCPEndpoint
	for i := range endpoints {
		if endpoints[i].Name == name {
			endpoint = &endpoints[i]
			break
		}
	}
	entry, entryErr := s.Queries.GetWorkspaceMcpServerByName(ctx, db.GetWorkspaceMcpServerByNameParams{WorkspaceID: workspaceID, Name: name})
	if entryErr != nil && !errors.Is(entryErr, pgx.ErrNoRows) {
		return pgtype.UUID{}, fmt.Errorf("load mcp library entry: %w", entryErr)
	}
	haveEntry := entryErr == nil

	token := ""
	switch {
	case endpoint == nil:
		created, err := ws.CreateMCPEndpoint(ctx, knowledge.MCPEndpointSpec{
			Name:             name,
			Description:      description,
			KnowledgeBaseIDs: kbIDs,
			Tools:            knowledge.ReadOnlyMCPTools,
		})
		if err != nil {
			return pgtype.UUID{}, fmt.Errorf("create mcp endpoint: %w", err)
		}
		endpoint, token = &created, created.Token
	case !haveEntry:
		rotated, err := ws.RotateMCPEndpointToken(ctx, endpoint.ID)
		if err != nil {
			return pgtype.UUID{}, fmt.Errorf("rotate mcp endpoint token: %w", err)
		}
		token = rotated.Token
	}
	if !sameStrings(endpoint.KnowledgeBaseIDs, kbIDs) {
		if _, err := ws.SetMCPEndpointKnowledgeBases(ctx, endpoint.ID, kbIDs); err != nil {
			return pgtype.UUID{}, fmt.Errorf("update mcp endpoint knowledge bases: %w", err)
		}
	}
	if haveEntry {
		if err := s.refreshLibraryURL(ctx, workspaceID, entry.ID, name, ws, *endpoint); err != nil {
			return pgtype.UUID{}, err
		}
		return entry.ID, nil
	}

	cfg, err := s.libraryConfig(endpoint.ID, token)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("encode mcp library entry: %w", err)
	}
	if s.McpLibrary == nil {
		return pgtype.UUID{}, errors.New("mcp library entry writer is not configured")
	}
	created, err := s.McpLibrary.CreateMcpLibraryEntry(ctx, workspaceID, actorID, name, cfg)
	if isUniqueViolation(err) {
		// Someone created the library entry by hand meanwhile; keep theirs.
		existing, getErr := s.Queries.GetWorkspaceMcpServerByName(ctx, db.GetWorkspaceMcpServerByNameParams{WorkspaceID: workspaceID, Name: name})
		if getErr != nil {
			return pgtype.UUID{}, fmt.Errorf("load mcp library entry: %w", getErr)
		}
		return existing.ID, nil
	}
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("create mcp library entry: %w", err)
	}
	return created, nil
}

// McpLibraryWriter stores a workspace MCP library entry. The handler implements
// it so every library config is sealed by the same codec as the rest of the
// workspace MCP configs; the service never writes the column itself.
type McpLibraryWriter interface {
	CreateMcpLibraryEntry(ctx context.Context, workspaceID, actorID pgtype.UUID, name string, config []byte) (pgtype.UUID, error)
	// McpLibraryEntryURL returns the endpoint URL the named entry holds.
	McpLibraryEntryURL(ctx context.Context, workspaceID pgtype.UUID, name string) (string, error)
	// ReplaceMcpLibraryConfig rewrites an entry's config, sealed like CreateMcpLibraryEntry.
	ReplaceMcpLibraryConfig(ctx context.Context, workspaceID, serverID pgtype.UUID, config []byte) error
}

// assignToLiveAgents binds the library entry to every live agent. It follows
// the assignment protocol of the MCP API: the workspace is locked against
// deletion and the server row against concurrent delete, so no binding can
// outlive either (the junction has no foreign keys).
func (s *KnowledgeService) assignToLiveAgents(ctx context.Context, workspaceID, serverID pgtype.UUID) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin agent assignment: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	if _, err := q.LockWorkspaceForChatSessionCreate(ctx, workspaceID); err != nil {
		return fmt.Errorf("lock workspace: %w", err)
	}
	if _, err := q.LockWorkspaceMcpServerForShare(ctx, db.LockWorkspaceMcpServerForShareParams{ID: serverID, WorkspaceID: workspaceID}); err != nil {
		return fmt.Errorf("lock mcp server: %w", err)
	}
	if _, err := q.AssignMcpServerToLiveAgents(ctx, db.AssignMcpServerToLiveAgentsParams{WorkspaceID: workspaceID, ServerID: serverID}); err != nil {
		return fmt.Errorf("assign mcp server to agents: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit agent assignment: %w", err)
	}
	return nil
}

// Ready reports whether the workspace finished enabling knowledge. It reads
// the registry only and never asks the sidecar, so claiming a task does not
// wait on it; a sidecar that is down surfaces to the agent as a failed MCP
// call, which is the degradation the spec asks for. A nil service, an
// unoffered deployment and a lookup failure are all "not ready".
func (s *KnowledgeService) Ready(ctx context.Context, workspaceID pgtype.UUID) bool {
	if ok, _ := s.offeredReason(); !ok {
		return false
	}
	row, err := s.Queries.GetWorkspaceKnowledge(ctx, workspaceID)
	return err == nil && row.State == KnowledgeStateReady
}
