-- Allow issues created from a Zalo chat: origin_type 'zalo_chat', origin_id the
-- chat_session id, as for the other chat channels.
--
-- The list is the one migration 998_issue_origin_union leaves (upstream and fork
-- origins together) plus zalo_chat. Migrations 667, 904 and 998 each recreated
-- the CHECK from their own list, so a list copied from an older one would drop
-- values that issues already use.
--
-- This only widens the allowed set. NOT VALID keeps it a catalog-only change that
-- holds ACCESS EXCLUSIVE briefly and scans no rows; widening cannot fail on
-- existing rows.
ALTER TABLE issue DROP CONSTRAINT IF EXISTS issue_origin_type_check;
ALTER TABLE issue ADD CONSTRAINT issue_origin_type_check
    CHECK (origin_type IN ('autopilot', 'quick_create', 'lark_chat', 'slack_chat', 'agent_create', 'dingtalk_chat', 'wecom_chat', 'telegram_chat', 'weixin_chat', 'zalo_chat', 'proposal', 'squad_request', 'directive'))
    NOT VALID;
