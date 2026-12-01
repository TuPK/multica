import { describe, expect, it } from "vitest";
import {
  FALLBACK_COMPANY_SETUP_READINESS,
  isCompanySetupReady,
  CompanySetupReadinessSchema,
  parseCompanySetupRefusal,
  type CompanySetupReadiness,
} from "./setup-schema";

const complete: CompanySetupReadiness = {
  runtime_online: true,
  secretary_id: "agent-1",
  secretary_desk_project_id: "project-1",
  secretary_runtime_bound: true,
  executive_floor: true,
  autopilot_daily: true,
  autopilot_weekly_paused: true,
  secretary_instructions_current: true,
  ready: true,
};

describe("CompanySetupReadinessSchema", () => {
  it("reads a complete checklist as it is", () => {
    expect(CompanySetupReadinessSchema.parse(complete)).toEqual(complete);
  });

  it("defaults every missing check to not set up", () => {
    expect(CompanySetupReadinessSchema.parse({ runtime_online: true })).toEqual({
      runtime_online: true,
      secretary_id: null,
      secretary_desk_project_id: null,
      secretary_runtime_bound: false,
      executive_floor: false,
      autopilot_daily: false,
      autopilot_weekly_paused: false,
      secretary_instructions_current: true,
      ready: false,
    });
  });

  it("reads whether the Secretary has a runtime, and defaults to not bound from an older server", () => {
    expect(CompanySetupReadinessSchema.parse(complete).secretary_runtime_bound).toBe(true);
    expect(CompanySetupReadinessSchema.parse({ secretary_id: "a" }).secretary_runtime_bound).toBe(false);
    expect(CompanySetupReadinessSchema.safeParse({ secretary_runtime_bound: "yes" }).success).toBe(false);
  });

  it("reads the Secretary desk id, and an empty one as not set up", () => {
    expect(CompanySetupReadinessSchema.parse(complete).secretary_desk_project_id).toBe("project-1");
    expect(
      CompanySetupReadinessSchema.parse({ secretary_desk_project_id: "" }).secretary_desk_project_id,
    ).toBeNull();
  });

  it("reads outdated Secretary instructions, and defaults to current when an older server omits it", () => {
    expect(CompanySetupReadinessSchema.parse({ ...complete, secretary_instructions_current: false })).toMatchObject({
      secretary_instructions_current: false,
    });
    expect(CompanySetupReadinessSchema.parse(complete)).toMatchObject({ secretary_instructions_current: true });
  });

  it("reads an empty secretary id as no secretary", () => {
    expect(CompanySetupReadinessSchema.parse({ secretary_id: "" }).secretary_id).toBeNull();
  });

  it("keeps fields a newer server adds", () => {
    expect(CompanySetupReadinessSchema.parse({ ...complete, weekly_summary: "x" })).toMatchObject({
      weekly_summary: "x",
    });
  });

  it("rejects a malformed check rather than reading it as true", () => {
    expect(CompanySetupReadinessSchema.safeParse({ runtime_online: "yes" }).success).toBe(false);
    expect(CompanySetupReadinessSchema.safeParse({ executive_floor: 1 }).success).toBe(false);
    expect(CompanySetupReadinessSchema.safeParse({ secretary_id: 42 }).success).toBe(false);
    expect(CompanySetupReadinessSchema.safeParse({ secretary_runtime_bound: 1 }).success).toBe(false);
    expect(CompanySetupReadinessSchema.safeParse(null).success).toBe(false);
    expect(CompanySetupReadinessSchema.safeParse([]).success).toBe(false);
  });

  it("falls back to nothing set up, so an unreadable checklist asks for setup", () => {
    expect(FALLBACK_COMPANY_SETUP_READINESS).toEqual({
      runtime_online: false,
      secretary_id: null,
      secretary_desk_project_id: null,
      secretary_runtime_bound: false,
      executive_floor: false,
      autopilot_daily: false,
      autopilot_weekly_paused: false,
      secretary_instructions_current: true,
      ready: false,
    });
  });
});

describe("isCompanySetupReady", () => {
  it("is true only when every check holds", () => {
    expect(isCompanySetupReady(complete)).toBe(true);
  });

  it("does not trust the server's ready flag over a missing check", () => {
    for (const key of [
      "runtime_online",
      "secretary_runtime_bound",
      "executive_floor",
      "autopilot_daily",
      "autopilot_weekly_paused",
    ] as const) {
      expect(isCompanySetupReady({ ...complete, [key]: false }), key).toBe(false);
    }
    expect(isCompanySetupReady({ ...complete, secretary_id: null })).toBe(false);
  });
});

describe("parseCompanySetupRefusal", () => {
  it("reads the conflict code and the install path", () => {
    expect(
      parseCompanySetupRefusal({ code: "floor_full", hint: "Free a seat.", docs_path: "/install-agent-runtime" }),
    ).toMatchObject({ code: "floor_full", hint: "Free a seat.", docs_path: "/install-agent-runtime" });
  });

  it("supplies the install path when a body omits it", () => {
    expect(parseCompanySetupRefusal({ code: "secretary_name_taken" })).toEqual({
      code: "secretary_name_taken",
      hint: "",
      docs_path: "/install-agent-runtime",
    });
  });

  it("returns null for other bodies", () => {
    expect(parseCompanySetupRefusal({ error: "forbidden" })).toBeNull();
    expect(parseCompanySetupRefusal({ code: 7 })).toBeNull();
    expect(parseCompanySetupRefusal(undefined)).toBeNull();
  });
});
