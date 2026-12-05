// Mirrors the delegora-cloud Billing module response shapes
// (delegora-cloud/docs/api/billing.md). These types are the contract our
// frontend consumes via /api/cloud-billing/* — delegora-api itself does
// not own the schema, it just proxies bytes. Keep field names verbatim
// with what the cloud sends.
//
// Unit convention (from the cloud doc):
//   - micro-credit (BIGINT): internal storage unit; 1 credit = 1_000_000 micro
//   - credit:                user-facing display unit; 1 USD = 1000 credit
// Always show users `*_credit` fields when present; only do math on
// `*_micro` to avoid float drift.

// GET /balance
export interface BillingBalance {
  owner_id: string;
  balance_micro: number;
  balance_credit: number;
  updated_at: string;
}

// `tx_type` values per the cloud doc's enum. Exported as a union for
// reference / display switches; the actual interface field below is
// typed as plain `string` so a future cloud-side enum widening doesn't
// crash the parser. Frontend should switch on these values when known
// and fall back to a generic display otherwise.
export type BillingTxType =
  | "topup"
  | "deduction"
  | "refund"
  | "expire"
  | "adjustment";

// `source` values per the cloud doc's enum. Same loosening rationale
// as BillingTxType above.
export type BillingTxSource =
  | "gateway"
  | "fleet"
  | "topup"
  | "refund"
  | "admin"
  | "system";

export interface BillingTransaction {
  id: string;
  owner_id: string;
  idempotency_key: string;
  // tx_type / source are widened to string here even though the cloud
  // doc enumerates a fixed set; see comment on BillingTxType. UIs that
  // care should switch on the value and gracefully default.
  tx_type: string;
  source: string;
  // amount_micro is positive for credits, negative for deductions.
  amount_micro: number;
  balance_after: number;
  reference_id: string;
  description: string;
  metadata: Record<string, unknown>;
  created_at: string;
}

export interface BillingTransactionsPage {
  items: BillingTransaction[];
  total: number;
  page: number;
  page_size: number;
}

// `source_type` of a credit batch. `purchase` = paid topup,
// `bonus`   = subscription / promo gift, `adjustment` = ops fix.
// Exported as a union for documentation; the field is widened to
// string in BillingBatch (same rationale as BillingTxType).
export type BillingBatchSourceType = "purchase" | "bonus" | "adjustment";

export interface BillingBatch {
  id: string;
  owner_id: string;
  source_tx_id: string;
  // Widened to string; see BillingBatchSourceType comment above.
  source_type: string;
  total_micro: number;
  remaining_micro: number;
  // expires_at omitted means the batch never expires. Bonus batches
  // typically carry an expiry; purchase batches typically don't.
  expires_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface BillingBatchesPage {
  items: BillingBatch[];
  total: number;
  page: number;
  page_size: number;
}

// Topup order lifecycle. `pending` = checkout open, `paid` = Stripe
// confirmed payment but credit not yet booked, `credited` = wallet
// updated, `failed`/`canceled` = terminal failures. Exported as a
// union for documentation; the field is widened to string in
// BillingTopup / BillingCheckoutSessionStatus.
export type BillingTopupStatus =
  | "pending"
  | "paid"
  | "credited"
  | "failed"
  | "canceled";

export interface BillingTopup {
  id: string;
  owner_id: string;
  amount_cents: number;
  currency: string;
  credits: number;
  bonus_credits: number;
  // Widened to string; see BillingTopupStatus comment.
  status: string;
  tier_id: string;
  stripe_checkout_id: string;
  // Set when status reaches `credited` and the purchase batch was
  // minted; before that the field is empty.
  purchase_batch_id?: string;
  created_at: string;
  updated_at: string;
}

export interface BillingTopupsPage {
  items: BillingTopup[];
  total: number;
  page: number;
  page_size: number;
}

// GET /price-tiers — returns server-authoritative purchasable tiers.
// Frontend should NEVER hard-code amount/credits; the upstream is the
// source of truth so prices can be updated without a frontend ship.
export interface BillingPriceTier {
  id: string;
  display_name: string;
  amount_cents: number;
  /** Currency of `amount_cents`; empty when the server sent none. */
  currency?: string;
  credits: number;
  // Both bonus fields are optional: when omitted, no bonus is granted.
  // When `bonus_expires_in` is omitted but `bonus_credits` is present,
  // the bonus credits never expire.
  bonus_credits?: number;
  // Go time.Duration string, e.g. "720h0m0s" = 30 days.
  bonus_expires_in?: string;
}

// POST /checkout-sessions
export interface CreateBillingCheckoutSessionRequest {
  tier_id: string;
  // Optional caller-provided email; only used by Stripe Checkout when
  // the owner doesn't yet have a Stripe customer record. Pass it when
  // we already know the user's email and want it pre-filled.
  customer_email?: string;
}

export interface CreateBillingCheckoutSessionResponse {
  order_id: string;
  session_id: string;
  // Stripe-hosted Checkout URL. Frontend redirects the browser here.
  url: string;
}

// GET /checkout-sessions/{session_id} — frontend polls this after
// returning from Stripe with `?session_id=...` to surface the credit
// status before the user navigates away.
export interface BillingCheckoutSessionStatus {
  order_id: string;
  // Widened to string; see BillingTopupStatus comment.
  status: string;
  amount_cents: number;
  credits: number;
  bonus_credits: number;
  currency: string;
  tier_id: string;
}

// POST /portal-sessions
export interface CreateBillingPortalSessionResponse {
  url: string;
}

// Workspace subscriptions (`/api/cloud-subscriptions/*`)
//
// Workspace-scoped, unlike the account-level wallet types above. The server
// injects the workspace from the authenticated request context. Clients never
// name a workspace, amount, or Price ID. Seat purchases use additive counts;
// Cloud validates and converts them to an absolute Stripe quantity.
//
// Every field the server may not know is nullable rather than defaulted. A
// missing value has to stay visibly unknown: rendering an absent plan as Free
// would turn an upstream outage into a silent downgrade of a paying workspace.

export type WorkspaceSubscriptionInterval = "month" | "year";

export type WorkspaceEntitlementLimit =
  | { mode: "limited"; limit: number }
  | { mode: "unlimited"; limit: null };

export type WorkspaceEntitlementLimitMode =
  WorkspaceEntitlementLimit["mode"];

export interface WorkspaceSubscriptionEntitlements {
  workspaceId: string;
  // Deliberately open strings: cloud may add plans and Stripe statuses without
  // a client release, and an unknown value must read as unknown, not as Free.
  plan: string;
  status: string;
  seats: number;
  limits: {
    issueCount: WorkspaceEntitlementLimit;
    autopilotRuns: WorkspaceEntitlementLimit;
    /** Attachment storage in bytes (MUL-9489); absent from older Cloud. */
    storageBytes?: WorkspaceEntitlementLimit | null;
    /** Dashboard history range in days. Null when Cloud did not send it. */
    dashboardHistoryDays?: WorkspaceEntitlementLimit | null;
    /** Monthly app calls (MUL-10047); absent from older Cloud. */
    appToolCalls?: WorkspaceEntitlementLimit | null;
  };
  currentPeriodEnd: string | null;
  snapshotExpiresAt: string | null;
  version: number;
}

/**
 * Everything the workspace Billing settings page needs about the current
 * subscription, served from cloud's own database — never a synchronous Stripe
 * call, so it stays readable while Stripe is degraded.
 */
/** `seat` plans are paid per seat in advance; `usage` plans are billed after use. */
export type WorkspaceBillingModel = "seat" | "usage";

/** One metered quantity of a usage plan for the current period. */
export interface WorkspaceUsageMeter {
  /** `tasks_run`, `storage_bytes` or `members`; open, so a new meter reads as unknown. */
  key: string;
  quantity: number;
  /** Minor units of the plan currency for `per` units. */
  unitPrice: number;
  per: number;
  /** Business discount in percent, 0 to 100. */
  discountPct: number;
  amount: number;
}

/** The current billing period of a usage plan, accrued up to the last rated day. */
export interface WorkspaceUsagePeriod {
  periodStart: string;
  periodEnd: string;
  currency: string;
  accruedAmount: number;
  creditLimit: number;
  /** The unpaid usage invoice, if any. Its presence is what blocks paid purchases. */
  unpaidOrderId: string | null;
  meters: WorkspaceUsageMeter[];
}

/** `GET /api/cloud-subscriptions/usage`. */
export interface WorkspaceSubscriptionUsage {
  billingModel: WorkspaceBillingModel;
  usage: WorkspaceUsagePeriod | null;
}

export interface WorkspaceSubscriptionSummary {
  entitlement: WorkspaceSubscriptionEntitlements;
  billingInterval: WorkspaceSubscriptionInterval | null;
  /** Authoritative current human-member count. Agents never take a seat. */
  humanMembers: number;
  /** Null when the workspace has no currently effective purchased capacity. */
  seatCapacity: WorkspaceSeatCapacity | null;
  cancelAtPeriodEnd: boolean;
  graceUntil: string | null;
  /** Whether a local Stripe customer exists; never use this as an action gate. */
  hasStripeCustomer: boolean;
  /** Cloud-authorized actions for this exact caller and effective snapshot. */
  availableActions: {
    checkout: boolean;
    portal: boolean;
    purchaseSeats: boolean;
    // Optional in the type only so existing fixtures keep compiling; the
    // schema always fills them in.
    changePlan?: boolean;
    cancel?: boolean;
    resume?: boolean;
  };
  /** A plan change scheduled for the next period; null when none. */
  pendingChange?: WorkspacePendingPlanChange | null;
  /** `usage` for a pay as you go plan; absent or `seat` otherwise. */
  billingModel?: WorkspaceBillingModel;
  /** The current period of a usage plan; null for a seat plan. */
  usage?: WorkspaceUsagePeriod | null;
  /**
   * How the workspace pays. Delegora Cloud does not send it; the platform sends
   * `manual` (bank transfer, confirmed by staff). Absent means Stripe. An open
   * string: a later provider must read as unknown.
   */
  paymentProvider?: string;
}

export interface IssueLimitUsage {
  used: number;
  limit: number;
}

export interface WorkspaceSeatCapacity {
  purchased: number;
  used: number;
  reserved: number;
  /** Server-computed purchased capacity not currently used or reserved. */
  available: number;
  /** Cloud-computed human-seat overcommit state. */
  overcommitted: boolean;
  version: number;
  /** A lower quantity already scheduled for the next period, if any. */
  pendingQuantity: number | null;
  activePurchase: WorkspaceSeatPurchaseSummary | null;
}

export interface WorkspaceSeatPurchaseSummary {
  requestId: string;
  targetSeats: number;
  status: "pending" | "processing" | "submitted";
  expiresAt: string | null;
}

/** Display-safe subset of a configured Stripe Price. IDs stay server-side. */
export interface WorkspaceSubscriptionPrice {
  currency: string;
  /** Minor currency units per licensed seat, e.g. 2000 for 20.00 in a two-decimal currency. */
  unitAmount: number;
  interval: WorkspaceSubscriptionInterval;
  intervalCount: number;
}

export interface WorkspaceSubscriptionPrices {
  month: WorkspaceSubscriptionPrice;
  year: WorkspaceSubscriptionPrice;
}

export interface CreateWorkspaceSubscriptionCheckoutRequest {
  interval: WorkspaceSubscriptionInterval;
  idempotencyKey: string;
  /** The plan to order. Only the platform reads it; omitted, the server picks one. */
  planKey?: string;
  /** The number of seats to order. Only the platform reads it. */
  seats?: number;
}

export interface CreateWorkspaceSubscriptionCheckoutResponse {
  requestId: string;
  sessionId: string;
  url: string;
}

export interface PreviewWorkspaceSeatPurchaseRequest {
  additionalSeats: number;
}

export interface WorkspaceSeatPurchasePreview {
  currentSeats: number;
  additionalSeats: number;
  resultingSeats: number;
  purchaseVersion: number;
  currency: string;
  /** Estimated immediate proration in minor units of the order currency. */
  prorationAmount: number;
  /** Estimated next full recurring invoice in minor currency units. */
  nextInvoiceAmount: number;
  quotedAt: string;
}

export interface PurchaseWorkspaceSeatsRequest {
  additionalSeats: number;
  expectedCurrentSeats: number;
  expectedPurchaseVersion: number;
  acceptedProrationAmount: number;
  currency: string;
  idempotencyKey: string;
}

export interface PurchaseWorkspaceSeatsResponse {
  requestId: string;
  currentSeats: number;
  additionalSeats: number;
  resultingSeats: number;
  currency: string;
  prorationAmount: number;
  nextInvoiceAmount: number;
  status: "pending" | "submitted" | "confirmed";
}

export interface WorkspaceSubscriptionSeatReconcileResult {
  workspaceId: string;
  action: string;
  version: number;
}

export interface CreateWorkspaceSubscriptionPortalResponse {
  url: string;
}

export type WorkspacePlanChangeMode = "charge" | "subscribe" | "schedule";

export interface WorkspacePendingPlanChange {
  planKey: string;
  interval: WorkspaceSubscriptionInterval;
  seats: number;
  requestedAt: string;
}

export interface PreviewWorkspacePlanChangeRequest {
  planKey: string;
  interval: WorkspaceSubscriptionInterval;
  seats: number;
}

export interface WorkspacePlanChangePreview {
  mode: WorkspacePlanChangeMode;
  planKey: string;
  interval: WorkspaceSubscriptionInterval;
  currentSeats: number;
  resultingSeats: number;
  currency: string;
  amount: number;
  vatAmount: number;
  effectiveAt: string;
  expectedVersion: number;
  quotedAt: string;
}

export interface CreateWorkspacePlanChangeRequest {
  planKey: string;
  interval: WorkspaceSubscriptionInterval;
  seats: number;
  acceptedAmount?: number;
  expectedVersion?: number;
  idempotencyKey: string;
}

export type CreateWorkspacePlanChangeResponse =
  | {
      outcome: "scheduled";
      planKey: string;
      interval: WorkspaceSubscriptionInterval;
      seats: number;
      effectiveAt: string;
      version: number;
      changed: boolean;
    }
  | {
      outcome: "order";
      requestId: string;
      // Open strings: the platform may add order kinds and statuses.
      kind: string;
      status: string;
      planKey: string;
      interval: WorkspaceSubscriptionInterval;
      seats: number;
      currency: string;
      amount: number;
      vatAmount: number;
      expiresAt: string;
    };

export interface WorkspacePendingPlanChangeCleared {
  pendingChange: null;
  version: number;
  changed: boolean;
}

export interface WorkspaceSubscriptionCancelState {
  cancelAtPeriodEnd: boolean;
  status: string;
  currentPeriodEnd: string | null;
  version: number;
  changed: boolean;
}

export type WorkspaceBillingAccountKind = "individual" | "business";

export interface WorkspaceBillingProfile {
  accountKind: WorkspaceBillingAccountKind;
  legalName: string;
  taxCode: string;
  address: string;
  invoiceEmail: string;
  verified: boolean;
}

export interface UpdateWorkspaceBillingProfileRequest {
  accountKind: WorkspaceBillingAccountKind;
  legalName?: string | null;
  taxCode?: string | null;
  address?: string | null;
  invoiceEmail?: string | null;
}

/**
 * Paid features (MUL-9482). The server evaluates each feature for the
 * workspace: `available` means it can be used and extended, `locked` means
 * the plan does not include it, so existing configuration keeps working and
 * can be reduced, but nothing can be added. The server enforces on every
 * write; this is only for rendering.
 */
export type PaidFeature =
  | "private_projects"
  | "guests"
  | "agent_invocation_members"
  | "runtime_member_sharing"
  | "team_app_accounts";

export type WorkspaceFeatureState = "available" | "locked";

export interface WorkspaceFeatures {
  features: Partial<Record<PaidFeature, WorkspaceFeatureState>>;
  /**
   * Numeric plan limits the server applies. The API client always fills it;
   * optional so hand-built values (tests, older caches) need not.
   */
  limits?: WorkspaceFeatureLimits;
}

export interface WorkspaceFeatureLimits {
  /**
   * How many calendar days back the dashboard can read (MUL-9490). Null when
   * nothing is enforced: off, observed, or self-hosted.
   */
  dashboardHistoryDays: number | null;
}

/**
 * The plan's member limit (MUL-9488). `off` means no limit applies, which is
 * also every self-hosted workspace; the counts are null then. Members and
 * pending invitations both take a slot; guests take none.
 */
/**
 * The plan's attachment storage limit (MUL-9489). `off` means no limit
 * applies, which is also every self-hosted workspace; the figures are null
 * then. Bytes are counted across every attachment in the workspace.
 */
export interface StorageUsage {
  action: "off" | "observe" | "enforce";
  /** Null also while a limit applies, when the server could not read usage in time. */
  usedBytes: number | null;
  limitBytes: number | null;
  /** Set only under enforce: observe never refuses an upload. */
  reached: boolean | null;
}

/**
 * The plan's monthly app call limit (MUL-10047): calls agents send to
 * connected apps, shared by the workspace. `off` means no limit applies,
 * which is also every self-hosted workspace; the figures are null then.
 */
export interface AppCallUsage {
  action: "off" | "observe" | "enforce";
  used: number | null;
  limit: number | null;
  /** Set only under enforce: observe never refuses a call. */
  reached: boolean | null;
  resetAt: string | null;
  /** This period's calls per person, for owners and admins; empty otherwise. */
  members: AppCallMemberUsage[];
}

export interface AppCallMemberUsage {
  /** Null for runs no person started. */
  userId: string | null;
  calls: number;
}

export interface MemberLimit {
  action: "off" | "observe" | "enforce";
  limit: number | null;
  members: number | null;
  pendingInvitations: number | null;
}

/** The plan's guest limit (MUL-10513), which grows with paid seats. */
export interface GuestLimit {
  action: "off" | "observe" | "enforce";
  limit: number | null;
  guests: number | null;
  /** Pending guest invitations; each holds a guest slot. */
  pendingInvitations: number | null;
}
