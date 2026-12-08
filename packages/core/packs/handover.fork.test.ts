// @vitest-environment node
import { describe, expect, it } from "vitest";
import { parseWithFallback } from "../api/schema";
import { handoverSchema } from "./handover.fork";

const sheet = {
  format: "delegora-handover/1",
  generated_at: "2026-12-08T00:00:00Z",
  state: "completed",
  work: { issue_id: "i-1", identifier: "TST-1", title: "Sample", project_id: null, project_title: null, done_at: "2026-12-08T01:00:00Z" },
  performers: [{ type: "agent", id: "a-1", name: "Drafter", provider: "claude", model: "m", step: "draft" }],
  checks: [{ step: "review", task: "check", title: "Check", result: "pass", checker_name: "Checker", closed_at: null }],
  rules: [{ regulation: "tst_register", code: "TST-012", cited_version: "1.0.0", status: "changed", text: "Rate." }],
  signoff: { name: "Owner", credential_kind: "tax_agent", signed_at: "2026-12-08T01:00:00Z" },
  durable: null,
  truncated: false,
};

describe("handoverSchema", () => {
  it("reads a well-formed sheet", () => {
    expect(handoverSchema.parse(sheet).checks[0]?.result).toBe("pass");
  });

  it("reads a malformed sheet as null, never as a broken one", () => {
    expect(parseWithFallback(null, handoverSchema, null, { endpoint: "test" })).toBeNull();
    expect(parseWithFallback({ format: "x" }, handoverSchema, null, { endpoint: "test" })).toBeNull();
  });

  it("gives an unknown state, result or rule status its safe default", () => {
    const parsed = handoverSchema.parse({
      ...sheet,
      state: "archived",
      checks: [{ ...sheet.checks[0], result: "waiting" }],
      rules: [{ ...sheet.rules[0], status: "superseded" }],
    });
    expect(parsed.state).toBe("open");
    expect(parsed.checks[0]?.result).toBe("pending");
    expect(parsed.rules[0]?.status).toBe("unknown");
  });

  it("keeps an unknown credential kind as written", () => {
    const parsed = handoverSchema.parse({ ...sheet, signoff: { ...sheet.signoff, credential_kind: "notary" } });
    expect(parsed.signoff?.credential_kind).toBe("notary");
  });

  it("defaults the lists and the flags a sheet may omit", () => {
    const parsed = handoverSchema.parse({ format: "delegora-handover/1", generated_at: "x", state: "open", work: { issue_id: "i" } });
    expect(parsed.performers).toEqual([]);
    expect(parsed.checks).toEqual([]);
    expect(parsed.rules).toEqual([]);
    expect(parsed.signoff).toBeNull();
    expect(parsed.truncated).toBe(false);
  });
});
