import { describe, expect, it } from "vitest";
import type { Intent } from "./schemas";
import { commentApprovalLine } from "./comment-approval";

function intent(overrides: Partial<Intent>): Intent {
  return {
    id: "d2e439a3-a39e-4e2a-a47e-15f167fc5ede",
    created_at: "",
    expires_at: "",
    agent_id: null,
    issue_id: "01a23f10-9f5b-731e-a0af-ddf7afd558ff",
    source: "declared",
    target: "github:TuPK/mua_ngon_ecommerce:main",
    effect_class: "share",
    state: "pending",
    call: { tool: "", account_id: "", args: { ref: "4347f36" } },
    call_sha256: "1b27526349b04451",
    preview: { kind: "generic", title: "", body_markdown: "", fields: [], recipients: [], amount_micros: null },
    rationale: "",
    decision_note: "",
    batch_key: "",
    ...overrides,
  } as Intent;
}

describe("commentApprovalLine", () => {
  it("quotes the declared reference for a declared action", () => {
    expect(commentApprovalLine(intent({}))).toBe(
      "duyệt d2e439a3-a39e-4e2a-a47e-15f167fc5ede 4347f36",
    );
  });

  it("quotes the call hash for an action the platform runs", () => {
    const hash = "a".repeat(64);
    expect(
      commentApprovalLine(intent({ source: "connected_app", call: { tool: "GMAIL_SEND_EMAIL", account_id: "x", args: {} }, call_sha256: hash })),
    ).toBe(`duyệt d2e439a3-a39e-4e2a-a47e-15f167fc5ede ${hash}`);
  });

  it("offers no comment line without an issue", () => {
    expect(commentApprovalLine(intent({ issue_id: null }))).toBeNull();
  });

  it("offers no comment line for a declared action without a reference", () => {
    expect(commentApprovalLine(intent({ call: { tool: "", account_id: "", args: {} } }))).toBeNull();
  });
});
