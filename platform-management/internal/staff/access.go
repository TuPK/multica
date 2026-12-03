package staff

// Access is how far a staff role may use an action.
type Access int

const (
	// None: the route does not exist for the role (a flat 404).
	None Access = iota
	// Own: only on objects inside the staff member's own tenant.
	Own
	// All: on every object of the platform.
	All
)

// The actions of the matrix in spec R6 section 3.6, one per row M1 to M29.
const (
	ActionStaffManage            = "staff.manage"             // M1
	ActionPlansManage            = "plans.manage"             // M2
	ActionPriceChangeManage      = "plans.price_change"       // M3
	ActionPriceChangeRead        = "plans.price_change.read"  // M4
	ActionAccountRequests        = "accounts.request"         // M5
	ActionTenantsList            = "tenants.list"             // M6
	ActionTenantsRead            = "tenants.read"             // M7
	ActionWorkspacesRead         = "workspaces.read"          // M8
	ActionNotesWrite             = "notes.write"              // M9
	ActionWorkspacesLock         = "workspaces.lock"          // M10
	ActionWorkspacesDeletion     = "workspaces.deletion"      // M11
	ActionSubscriptionsManage    = "subscriptions.manage"     // M12
	ActionOrdersRead             = "orders.read"              // M13
	ActionOrdersDecide           = "orders.decide"            // M14
	ActionUsageWriteOff          = "usage.write_off"          // M15
	ActionPaymentsManage         = "payments.manage"          // M16
	ActionOverviewRead           = "overview.read"            // M17
	ActionUsersRead              = "users.read"               // M18
	ActionAccountsControl        = "accounts.control"         // M19
	ActionAuditRead              = "audit.read"               // M20
	ActionMembersAdd             = "members.add"              // M21
	ActionMemberRequests         = "member_requests.manage"   // M22
	ActionWorkspaceDeleteNow     = "workspaces.delete_now"    // M23
	ActionTenantDeleteNow        = "tenants.delete_now"       // M24
	ActionAccountDeleteNow       = "accounts.delete_now"      // M25
	ActionAccountDeleteChoice    = "accounts.delete_choice"   // M26
	ActionDeletionRequestsRead   = "deletion_requests.read"   // M27
	ActionDeletionRequestsAct    = "deletion_requests.manage" // M28
	ActionConsoleSignIn          = "console.sign_in"          // M29
	ActionPlansRead              = "plans.read"               // M30
	ActionPlanHistoryRead        = "plans.history"            // M32
	ActionWorkspacesList         = "workspaces.list"          // M33
	ActionWorkspaceExport        = "workspaces.export"        // M34
	ActionTenantUsersRead        = "tenant_users.read"        // M35
	ActionMembersRemove          = "members.remove"           // M36
	ActionMembersChangeRole      = "members.change_role"      // M37
	ActionTenantLimitOverride    = "tenants.limit_override"   // M40
	ActionTenantLimitCap         = "tenants.limit_cap"        // platform grant of floors and rooms to a tenant
	ActionRuntimesRead           = "runtimes.read"            // M41
	ActionRuntimeStatus          = "runtimes.status"          // M42
	ActionRuntimeUnregister      = "runtimes.unregister"      // M43
	ActionTenantPolicyRead       = "tenant_policy.read"       // M44
	ActionTenantPolicyWrite      = "tenant_policy.write"      // M45
	ActionQuotaRequestsRead      = "quota_requests.read"      // M46
	ActionTenantResourcesRead    = "tenant_resources.read"    // M38
	ActionSystemResourcesRead    = "system_resources.read"    // M39
	ActionQuotaRequestDecide     = "quota_requests.decide"    // M47
	ActionQuotaRequestCreate     = "quota_requests.create"    // M48
	ActionSignupApprovalsRead    = "signup_approvals.read"    // signup approval queue
	ActionSignupApprovalsDecide  = "signup_approvals.decide"  // approve or reject a signup
	ActionAuditExport            = "audit.export"             // M51
	ActionLegalHoldManage        = "legal_holds.manage"       // M50
	ActionApprovalsDecide        = "approvals.decide"         // M49
	ActionTenantStatus           = "tenants.status"           // M52
	ActionTenantsCreate          = "tenants.create"           // system_admin creates an empty tenant
	ActionTenantWorkspacesAdd    = "tenant_workspaces.add"    // TM1 system_admin links a workspace to a tenant
	ActionTenantWorkspacesRemove = "tenant_workspaces.remove" // TM2 system_admin unlinks a workspace from its tenant
	ActionTenantWorkspacesMove   = "tenant_workspaces.move"   // TM3 system_admin moves a workspace to another tenant
	ActionTenantUsersAdd         = "tenant_users.add"         // TM4 system_admin adds a user to a tenant
	ActionTenantBulkStatus       = "tenants.bulk_status"      // TM5 system_admin locks or unlocks several workspaces or users of a tenant
	ActionUsersCreate            = "users.create"             // create an account; admin only in its own tenant
	ActionUsersTrialExtend       = "users.trial_extend"       // add days to the trial of accounts; system_admin only
	ActionManagedAgentsRead      = "managed_agents.read"      // list managed agents; system_admin and support
	ActionManagedAgentsWrite     = "managed_agents.write"     // create, change, pause and resume; system_admin only
	ActionPaymentAccountRead     = "payment_account.read"     // list the masked bank accounts that receive transfers; system_admin only
	ActionPaymentAccountManage   = "payment_account.manage"   // create, approve, activate and retire one; system_admin only, not billing
	ActionPaymentRefundManage    = "payment_refund.manage"    // read, record, complete and cancel refunds of paid orders; system_admin and billing
	ActionFleetRead              = "fleet.read"               // list managed machines and model caps; system_admin only
	ActionFleetWrite             = "fleet.write"              // stop and remove a machine, set a model cap; system_admin only
)

// roleOrder is the order of RolesWith and of the columns of matrix.
var roleOrder = []Role{RoleSystemAdmin, RoleAdmin, RoleSupport, RoleBilling}

// matrix is spec R6 section 3.6: what each role may do, one row per action, in
// the order system_admin, admin, support, billing. It replaces the additive
// rank of the first spec: a role has exactly the access written here.
var matrix = map[string][4]Access{
	ActionStaffManage:            {All, None, None, None},
	ActionPlansManage:            {All, None, None, None},
	ActionPlansRead:              {All, All, None, None},
	ActionPlanHistoryRead:        {All, None, None, All},
	ActionWorkspacesList:         {All, Own, All, All},
	ActionWorkspaceExport:        {All, Own, None, None},
	ActionTenantUsersRead:        {All, Own, All, All},
	ActionMembersRemove:          {All, Own, None, None},
	ActionMembersChangeRole:      {All, Own, None, None},
	ActionTenantLimitOverride:    {All, Own, None, All},
	ActionTenantLimitCap:         {All, None, None, None},
	ActionRuntimesRead:           {All, Own, All, None},
	ActionRuntimeStatus:          {All, Own, None, None},
	ActionRuntimeUnregister:      {All, Own, None, None},
	ActionTenantPolicyRead:       {All, Own, All, None},
	ActionTenantPolicyWrite:      {All, Own, None, None},
	ActionQuotaRequestsRead:      {All, Own, None, All},
	ActionTenantResourcesRead:    {All, Own, All, All},
	ActionSystemResourcesRead:    {All, None, None, None},
	ActionQuotaRequestDecide:     {All, None, None, None},
	ActionQuotaRequestCreate:     {All, Own, None, None},
	ActionSignupApprovalsRead:    {All, None, None, None},
	ActionSignupApprovalsDecide:  {All, None, None, None},
	ActionAuditExport:            {All, Own, None, None},
	ActionLegalHoldManage:        {All, None, None, None},
	ActionApprovalsDecide:        {All, None, None, None},
	ActionTenantStatus:           {All, Own, All, None},
	ActionPriceChangeManage:      {All, None, None, None},
	ActionPriceChangeRead:        {All, None, None, All},
	ActionAccountRequests:        {All, None, None, None},
	ActionTenantsList:            {All, Own, All, All},
	ActionTenantsCreate:          {All, None, None, None},
	ActionUsersCreate:            {All, Own, None, None},
	ActionUsersTrialExtend:       {All, None, None, None},
	ActionManagedAgentsRead:      {All, None, All, None},
	ActionManagedAgentsWrite:     {All, None, None, None},
	ActionPaymentAccountRead:     {All, None, None, None},
	ActionPaymentAccountManage:   {All, None, None, None},
	ActionPaymentRefundManage:    {All, None, None, All},
	ActionTenantWorkspacesAdd:    {All, None, None, None},
	ActionTenantWorkspacesRemove: {All, None, None, None},
	ActionTenantWorkspacesMove:   {All, None, None, None},
	ActionTenantUsersAdd:         {All, None, None, None},
	ActionTenantBulkStatus:       {All, None, None, None},
	ActionTenantsRead:            {All, Own, All, All},
	ActionWorkspacesRead:         {All, Own, All, All},
	ActionNotesWrite:             {All, Own, All, All},
	ActionWorkspacesLock:         {All, Own, All, None},
	ActionWorkspacesDeletion:     {All, Own, None, None},
	ActionSubscriptionsManage:    {All, None, None, All},
	ActionOrdersRead:             {All, Own, None, All},
	ActionOrdersDecide:           {All, None, None, All},
	ActionUsageWriteOff:          {All, None, None, None},
	ActionPaymentsManage:         {All, None, None, All},
	ActionOverviewRead:           {All, None, All, All},
	ActionUsersRead:              {All, Own, All, All},
	ActionAccountsControl:        {All, None, All, None},
	ActionAuditRead:              {All, Own, All, All},
	ActionMembersAdd:             {All, Own, None, None},
	ActionMemberRequests:         {All, Own, None, None},
	ActionWorkspaceDeleteNow:     {All, Own, None, None},
	ActionTenantDeleteNow:        {All, None, None, None},
	ActionAccountDeleteNow:       {All, None, None, None},
	ActionAccountDeleteChoice:    {All, None, None, None},
	ActionDeletionRequestsRead:   {All, Own, None, None},
	ActionDeletionRequestsAct:    {All, Own, None, None},
	ActionFleetRead:              {All, None, None, None},
	ActionFleetWrite:             {All, None, None, None},
	ActionConsoleSignIn:          {All, All, All, All},
}

// Actions returns every action of the matrix.
func Actions() []string {
	out := make([]string, 0, len(matrix))
	for a := range matrix {
		out = append(out, a)
	}
	return out
}

// Allowed returns how far role may use action. An unknown role or action is
// None.
func Allowed(role Role, action string) Access {
	row, ok := matrix[action]
	if !ok {
		return None
	}
	for i, r := range roleOrder {
		if r == role {
			return row[i]
		}
	}
	return None
}

// RolesWith returns the roles that may use action on every object: the role
// list of a route whose handler does not scope its reads and writes. A role
// with Own access is left out.
func RolesWith(action string) []Role {
	var out []Role
	for _, r := range roleOrder {
		if Allowed(r, action) == All {
			out = append(out, r)
		}
	}
	return out
}

// RolesScoped returns the roles that may use action on every object or, with
// Own access, on the objects of their own tenant. A route that applies the
// staff member's Scope lists these roles.
func RolesScoped(action string) []Role {
	var out []Role
	for _, r := range roleOrder {
		if Allowed(r, action) != None {
			out = append(out, r)
		}
	}
	return out
}
