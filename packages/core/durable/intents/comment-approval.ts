import type { Intent } from "./schemas";

/**
 * The first line of a comment that approves this intent on its issue: "duyệt <intent id> <token>".
 * The token is the reference a declared action names, or the call hash of an action the
 * platform runs. The server matches the line exactly (durable spec 5.3). Null when the intent
 * has no issue to comment on, or no token to quote, so it can be approved only in the Inbox.
 */
export function commentApprovalLine(intent: Intent): string | null {
  if (!intent.issue_id) return null;
  const token =
    intent.source === "declared"
      ? String(intent.call?.args.ref ?? "")
      : intent.call_sha256;
  if (!token) return null;
  return `duyệt ${intent.id} ${token}`;
}
