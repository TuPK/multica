// Package schemacheck stops the platform service at start when the database
// lacks a migration the service needs. The service runs no migrations itself;
// the Delegora server's migrate command owns the schema.
package schemacheck

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Required lists the migration versions, as recorded in schema_migrations,
// that create or change a table the platform reads or writes. A step that adds
// a migration for such a table adds its version here in the same commit; the
// scan test in this package fails when one is missing. Keep the list sorted.
var Required = []string{
	"1007_payment_notice",                        // payment_notice: bank transfer notices, no raw body
	"1008_payment_notice_event_uidx",             // payment_notice: unique index on provider event
	"1009_payment_notice_id_uidx",                // payment_notice: unique index on id
	"1010_payment_notice_review_idx",             // payment_notice: partial index, needs_review queue
	"1011_einvoice_issuance",                     // einvoice_issuance: table
	"1012_einvoice_issuance_order_uidx",          // einvoice_issuance: unique index on order and revision
	"1013_einvoice_issuance_due_idx",             // einvoice_issuance: partial index, pending queue
	"1016_tenant",                                // tenant: table
	"1017_tenant_id_uidx",                        // tenant: unique index on id
	"1018_tenant_workspace",                      // tenant_workspace: table
	"1019_tenant_workspace_ws_uidx",              // tenant_workspace: unique index on workspace_id
	"1020_tenant_workspace_tenant_idx",           // tenant_workspace: index on tenant_id
	"1021_tenant_backfill",                       // tenant, tenant_workspace: one tenant per existing workspace
	"1022_platform_member_request",               // platform_member_request: table
	"1023_platform_member_request_id_uidx",       // platform_member_request: unique index on id
	"1024_platform_member_request_live_uidx",     // platform_member_request: partial unique index on workspace_id, kind, email, pending rows
	"1025_platform_deletion_request",             // platform_deletion_request: table
	"1026_platform_deletion_request_id_uidx",     // platform_deletion_request: unique index on id
	"1027_platform_deletion_request_live_uidx",   // platform_deletion_request: partial unique index on kind, target_id, live rows
	"1028_platform_deletion_request_tenant",      // platform_deletion_request: tenant_id column
	"1029_platform_deletion_request_tenant_idx",  // platform_deletion_request: index on tenant_id, created_at
	"1031_platform_runtime",                      // platform_runtime: table (R6 3b.5)
	"1032_platform_runtime_uidx",                 // platform_runtime: unique index on runtime_id
	"1033_tenant_policy",                         // tenant_policy: table (R6 3c.4)
	"1034_tenant_policy_uidx",                    // tenant_policy: unique index on tenant_id
	"1035_quota_request",                         // quota_request: table (R6 3c.5)
	"1036_quota_request_id_uidx",                 // quota_request: unique index on id
	"1037_quota_request_live_uidx",               // quota_request: one pending per workspace and gate
	"1038_legal_hold",                            // legal_hold: table (R6 3c.7)
	"1039_legal_hold_live_uidx",                  // legal_hold: one live hold per scope
	"1149_plan_floor_room_limits",                // plan: floors and rooms keys in limits
	"1150_tenant_limit_caps",                     // tenant: limit_caps column
	"1151_managed_agent",                         // managed_agent: table, read by the managed agent console and charge jobs
	"1152_managed_agent_agent_uidx",              // managed_agent: unique index on agent_id
	"1153_managed_agent_workspace_idx",           // managed_agent: index on workspace_id
	"1154_managed_agent_task_charge",             // managed_agent_task_charge: table, one row per charged task
	"1155_managed_agent_task_charge_task_uidx",   // managed_agent_task_charge: unique index on task_id
	"1156_managed_agent_task_charge_period_idx",  // managed_agent_task_charge: index on agent_id, period
	"1157_managed_agent_pricing",                 // managed_agent_pricing: table, one row per effective date
	"1158_managed_agent_pricing_effective_uidx",  // managed_agent_pricing: unique index on effective_from
	"1159_managed_agent_period",                  // managed_agent_period: table, profit snapshot per agent and month
	"1160_managed_agent_period_uidx",             // managed_agent_period: unique index on agent_id, period
	"1162_platform_notification",                 // platform_notification: table, the console bell's notices
	"1163_platform_notification_id_uidx",         // platform_notification: unique index on id
	"1164_platform_notification_recipient_uidx",  // platform_notification: unique index on recipient, kind, source
	"1165_platform_notification_recipient_idx",   // platform_notification: index on recipient, created_at
	"1166_platform_payment_account",              // platform_payment_account: table, sealed bank account that receives transfers
	"1167_billing_order_payment_account",         // billing_order_payment_account: table
	"1168_platform_payment_account_id_uidx",      // platform_payment_account: unique index on id
	"1169_platform_payment_account_active_uidx",  // platform_payment_account: partial unique index on currency, active rows
	"1170_platform_payment_account_approval",     // platform_payment_account: approved_by, approved_at, single_admin_assumed
	"1171_payment_refund",                        // payment_refund: table, refund records of paid orders
	"1172_payment_refund_id_uidx",                // payment_refund: unique index on id
	"1173_payment_refund_order_idx",              // payment_refund: index on order_id
	"1174_platform_payment_account_verification", // platform_payment_account: test transfer columns
	"1175_payment_refund_kind",                   // payment_refund: kind, notice_id, revoke flags; order_id nullable
	"1177_platform_node",                         // platform_node, platform_node_token: tables, the managed machine of a workspace and its tokens
	"1178_platform_node_workspace_uidx",          // platform_node: unique index on workspace_id
	"1179_platform_node_id_uidx",                 // platform_node: unique index on id
	"1180_platform_node_instance_uidx",           // platform_node: unique index on instance_id
	"1181_platform_node_token_hash_uidx",         // platform_node_token: unique index on token_hash
	"1182_platform_node_token_node_idx",          // platform_node_token: index on node_id
	"1183_platform_model_usage",                  // platform_model_usage: table, what the model gateway metered per workspace, node and day
	"1184_platform_model_usage_uidx",             // platform_model_usage: unique index on workspace, day, node
	"1185_platform_model_usage_day_idx",          // platform_model_usage: index on usage_day
	"1186_platform_model_cap",                    // platform_model_cap: table, the model gateway spending caps
	"1187_platform_model_cap_uidx",               // platform_model_cap: unique index on kind, workspace_id
	"651_platform_account",                       // platform_account: table
	"652_platform_account_user_idx",              // platform_account: unique index on user_id
	"653_platform_account_status_idx",            // platform_account: partial index on status
	"654_audit_event",                            // audit_event: table
	"655_audit_event_id_idx",                     // audit_event: unique index on id
	"656_audit_event_workspace_created_idx",      // audit_event: index on workspace_id, created_at
	"657_audit_event_actor_created_idx",          // audit_event: index on actor_id, created_at
	"658_user_consent",                           // user_consent: table
	"659_user_consent_uidx",                      // user_consent: unique index on user_id, document, version
	"660_audit_event_created_idx",                // audit_event: index on created_at
	"663_platform_staff",                         // platform_staff: table
	"664_platform_staff_user_idx",                // platform_staff: partial unique index on user_id
	"665_platform_workspace",                     // platform_workspace: table
	"666_platform_workspace_uidx",                // platform_workspace: unique index on workspace_id
	"667_platform_workspace_status_idx",          // platform_workspace: partial index on status
	"668_platform_note",                          // platform_note: table
	"669_platform_note_workspace_idx",            // platform_note: index on workspace_id, created_at
	"670_plan",                                   // plan: table
	"671_plan_key_uidx",                          // plan: unique index on key
	"672_workspace_subscription",                 // workspace_subscription: table
	"673_workspace_subscription_uidx",            // workspace_subscription: unique index on workspace_id
	"674_platform_seat_operation",                // platform_seat_operation: table
	"675_platform_seat_operation_uidx",           // platform_seat_operation: unique index on workspace_id, operation_token
	"676_platform_seat_operation_state_idx",      // platform_seat_operation: index on workspace_id, state
	"677_billing_order",                          // billing_order: table
	"678_billing_order_id_uidx",                  // billing_order: unique index on id
	"679_billing_order_idem_uidx",                // billing_order: partial unique index on workspace_id, idempotency_key
	"680_billing_order_transfer_uidx",            // billing_order: unique index on transfer_code
	"681_billing_order_status_idx",               // billing_order: index on status, created_at
	"682_billing_order_workspace_idx",            // billing_order: index on workspace_id, created_at
	"683_billing_notice",                         // billing_notice: table
	"684_billing_notice_key_uidx",                // billing_notice: unique index on workspace_id, notice_key
	"685_workspace_export",                       // workspace_export: table
	"686_workspace_subscription_status_idx",      // workspace_subscription: index on status, current_period_end
	"687_workspace_export_running_uidx",          // workspace_export: partial unique index on workspace_id
	"688_platform_note_id_uidx",                  // platform_note: unique index on id
	"689_platform_usage_daily",                   // platform_usage_daily: table
	"690_platform_usage_daily_uidx",              // platform_usage_daily: unique index on workspace_id, day
	"938_plan_description",                       // plan: description column (R6 3b.1)
	"941_plan_max_workspaces",                    // plan: max_workspaces key in limits
	"942_platform_staff_tenant",                  // platform_staff: tenant_id column, set for the admin role
	"943_platform_staff_tenant_idx",              // platform_staff: partial index on tenant_id
	"944_platform_staff_system_admin",            // platform_staff: old admin rows become system_admin
	"945_audit_event_tenant",                     // audit_event: tenant_id column
	"946_audit_event_tenant_created_idx",         // audit_event: partial index on tenant_id, created_at
	"953_plan_subscription_r5",                   // plan, workspace_subscription: R5 columns
	"954_billing_profile",                        // billing_profile: table
	"955_billing_profile_uidx",                   // billing_profile: unique index on workspace_id
	"961_usage_charge",                           // usage_charge: table
	"962_usage_charge_uidx",                      // usage_charge: unique index on workspace_id, day, meter
	"963_usage_charge_order_idx",                 // usage_charge: partial index on order_id
	"964_plan_price_change",                      // plan_price_change: table
	"965_plan_price_change_scheduled_uidx",       // plan_price_change: partial unique index on plan_key, scheduled rows
	"966_platform_account_request",               // platform_account_request: table
	"967_platform_account_request_id_uidx",       // platform_account_request: unique index on id
	"968_platform_account_request_email_uidx",    // platform_account_request: partial unique index on email, live requests
	"969_billing_order_usage_expiry",             // billing_order: expires_at nullable for usage invoices
}

// Queryer is the part of a pgx pool, connection or transaction that Check uses.
type Queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// MissingError lists the required versions that schema_migrations lacks.
type MissingError struct {
	Versions []string
}

func (e *MissingError) Error() string {
	return fmt.Sprintf("database schema is missing required migrations: %s (run the Delegora server's migrate command)", strings.Join(e.Versions, ", "))
}

// Check returns a *MissingError when any of required is not recorded in
// schema_migrations.
func Check(ctx context.Context, q Queryer, required []string) error {
	rows, err := q.Query(ctx, `SELECT version FROM schema_migrations WHERE version = ANY($1)`, required)
	if err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	defer rows.Close()
	var applied []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return fmt.Errorf("read schema_migrations: %w", err)
		}
		applied = append(applied, v)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	if m := missing(required, applied); len(m) > 0 {
		return &MissingError{Versions: m}
	}
	return nil
}

func missing(required, applied []string) []string {
	have := make(map[string]bool, len(applied))
	for _, v := range applied {
		have[v] = true
	}
	var out []string
	for _, v := range required {
		if !have[v] {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
