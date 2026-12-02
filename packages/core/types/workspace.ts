/**
 * `viewer` reads what a member reads and writes nothing but personal state
 * (spec 6.6). A role the server sends that this list does not name is a viewer.
 * A guest (MUL-9420) sees only the projects in its `project_ids`, cannot edit
 * issue properties or run agents, and takes no seat.
 */
export type MemberRole = "owner" | "admin" | "member" | "viewer" | "guest";

export interface WorkspaceRepo {
  url: string;
  description?: string;
}

export interface Workspace {
  id: string;
  name: string;
  slug: string;
  description: string | null;
  context: string | null;
  settings: Record<string, unknown>;
  repos: WorkspaceRepo[];
  issue_prefix: string;
  avatar_url: string | null;
  /**
   * The agent that writes the boss's briefs; null when unset. Optional so an
   * installed client keeps working against a backend that predates it.
   */
  secretary_agent_id?: string | null;
  /**
   * Tenant the workspace belongs to. Optional so an installed client keeps
   * working against backends or list payloads that omit it.
   */
  tenant_id?: string;
  created_at: string;
  updated_at: string;
  pinned_at?: string | null;
}

/**
 * One MCP server in the workspace's library.
 *
 * This is the WHOLE read shape: the stored configuration is write-only, so
 * urls, commands, headers, and env never leave the server for any role. UI
 * that needs to change an entry sends a replacement rather than editing what
 * it read back.
 *
 * `enabled` is only present on an AGENT's assignment list, where it is the
 * per-agent toggle; the workspace library listing has no binding to report.
 */
export interface WorkspaceMcpServer {
  id: string;
  workspace_id: string;
  name: string;
  transport: string;
  enabled?: boolean;
  /**
   * Live agents the entry is assigned to. Only the workspace library listing
   * carries it, and servers older than this field omit it.
   */
  agent_count?: number;
  created_at: string;
  updated_at: string;
}

export type UiMode = "simple" | "full";

export interface Member {
  id: string;
  workspace_id: string;
  user_id: string;
  role: MemberRole;
  created_at: string;
}

export interface User {
  id: string;
  name: string;
  email: string;
  avatar_url: string | null;
  onboarded_at: string | null;
  /**
   * JSONB payload from the server. Typed as `unknown` here so this module
   * stays independent of the questionnaire shape — the onboarding views
   * cast into `Partial<QuestionnaireAnswers>` when reading. Server always
   * returns an object (defaults to `{}`), never null.
   */
  onboarding_questionnaire: Record<string, unknown>;
  /** Preferred UI language. null means "follow client/system". */
  language: string | null;
  /**
   * Free-form self-description (role, stack, preferences). Injected into
   * the agent brief so coding agents have cheap, durable context about
   * who is requesting the work. Server always returns a string —
   * NOT NULL DEFAULT '' at the column level, empty when unset.
   */
  profile_description: string;
  /** Pinned IANA tz; null means "use browser-detected tz at render time". */
  timezone: string | null;
  /**
   * Newest release whose What's new highlights the user has dismissed.
   * null = never dismissed; undefined = the server predates read tracking,
   * so the client must not auto-open the card (it would reappear forever).
   */
  whats_new_seen_version?: string | null;
  /** Legal documents the user has not accepted at their current version. */
  consent_required?: ConsentRequirement[];
  /** RFC 3339 UTC. Set only while the account waits to be deleted. */
  deletion_scheduled_at?: string | null;
  /**
   * "Star us on GitHub" prompt bookkeeping. An undefined count means the
   * server predates it, so the client must never show the prompt.
   */
  star_prompt_shown_count?: number;
  star_prompt_last_shown_at?: string | null;
  star_prompt_starred_at?: string | null;
  /**
   * Operator approval of public signup: pending and rejected accounts see the
   * approval screen instead of a workspace. Set by the client schema (a missing
   * key from an older server reads as approved).
   */
  approval_status: "pending" | "approved" | "rejected";
  /** True when the user holds an active platform_staff grant. */
  is_platform_staff: boolean;
  /**
   * End of the trial of a public-signup account (RFC 3339). Absent when the
   * account has no trial, and on responses other than the account's own profile.
   */
  trial_ends_at?: string | null;
  /** True when the trial ended and no workspace of the account is on a paid plan. */
  trial_expired?: boolean;
  /** True when the user is an active system administrator of the platform. */
  is_platform_system_admin?: boolean;
  /** Preferred experience mode ("simple" | "full"). Absent on older servers. */
  ui_mode?: UiMode;
  created_at: string;
  updated_at: string;
}

export interface ConsentRequirement {
  document: string;
  version: string;
  url: string;
}

export interface MemberWithUser {
  id: string;
  workspace_id: string;
  user_id: string;
  role: MemberRole;
  created_at: string;
  name: string;
  email: string;
  avatar_url: string | null;
  /** The projects a guest can access. Absent for every other role. */
  project_ids?: string[];
}

export interface Invitation {
  id: string;
  workspace_id: string;
  inviter_id: string;
  invitee_email: string;
  invitee_user_id: string | null;
  role: MemberRole;
  status: "pending" | "accepted" | "declined" | "expired";
  created_at: string;
  updated_at: string;
  expires_at: string;
  inviter_name?: string;
  inviter_email?: string;
  workspace_name?: string;
  /** The projects a guest invitation grants. */
  project_ids?: string[];
}

export interface ShareLink {
  id: string;
  workspace_id: string;
  code: string;
  created_by: string;
  role: MemberRole;
  expires_at: string | null;
  max_uses: number | null;
  use_count: number;
  is_active: boolean;
  created_at: string;
  creator_name?: string;
  creator_email?: string;
}

export interface ShareLinkInfo {
  workspace_name: string;
  workspace_slug: string;
  creator_name?: string;
  role: MemberRole;
}
