// @vitest-environment node
import { describe, expect, it } from "vitest";
import { credentialListSchema, credentialSchema, EMPTY_CREDENTIAL_LIST } from "./schemas.fork";

const row = {
  id: "c1",
  user_id: "u1",
  kind: "tax_agent",
  number: null,
  issuer: null,
  valid_until: null,
  status: "confirmed",
  confirmed_at: "2026-12-08T00:00:00Z",
  revoked_at: null,
  created_at: "2026-12-07T00:00:00Z",
};

describe("credential schemas", () => {
  it("reads a list of credentials, hidden number and issuer included", () => {
    const parsed = credentialListSchema.parse({ credentials: [row] });
    expect(parsed.credentials[0]).toMatchObject({ kind: "tax_agent", number: null, status: "confirmed" });
  });

  it("gives an unknown status the pending default, so an unconfirmed reading never signs", () => {
    expect(credentialSchema.parse({ ...row, status: "signed_by_magic" }).status).toBe("pending");
  });

  it("keeps a kind it does not know as written", () => {
    expect(credentialSchema.parse({ ...row, kind: "surgeon" }).kind).toBe("surgeon");
  });

  it("treats a malformed list as empty", () => {
    expect(credentialListSchema.safeParse({ credentials: "nope" }).success).toBe(false);
    expect(EMPTY_CREDENTIAL_LIST.credentials).toEqual([]);
  });
});
