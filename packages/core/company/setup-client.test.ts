import { afterEach, describe, expect, it, vi } from "vitest";
import { AGENT_INSTRUCTION_TEMPLATES } from "../agents/instruction-templates";
import { ApiClient } from "../api/client";
import { buildCompanySetupRequest } from "./setup-query";
import {
  FALLBACK_COMPANY_SETUP_READINESS,
  type CompanySetupReadiness,
} from "./setup-schema";

afterEach(() => {
  vi.unstubAllGlobals();
});

function respond(body: unknown, status = 200) {
  const fetchMock = vi.fn().mockResolvedValue(
    new Response(body === undefined ? "" : JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const complete: CompanySetupReadiness = {
  runtime_online: true,
  secretary_id: "agent-1",
  secretary_desk_project_id: "desk-1",
  secretary_runtime_bound: true,
  executive_floor: true,
  autopilot_daily: true,
  autopilot_weekly_paused: true,
  secretary_instructions_current: true,
  ready: true,
};

describe("ApiClient Secretary setup", () => {
  it("GET /api/company/setup reads the checklist", async () => {
    const fetchMock = respond(complete);

    const out = await new ApiClient("https://api.test").getCompanySetup();

    expect(out).toEqual(complete);
    expect(fetchMock.mock.calls[0]?.[0]).toBe("https://api.test/api/company/setup");
  });

  it("GET falls back to nothing set up for a malformed checklist", async () => {
    for (const body of [null, [], { runtime_online: "yes" }, { secretary_id: 5 }, { secretary_runtime_bound: "yes" }]) {
      respond(body);
      expect(await new ApiClient("https://api.test").getCompanySetup(), JSON.stringify(body)).toEqual(
        FALLBACK_COMPANY_SETUP_READINESS,
      );
    }
  });

  it("POST /api/company/setup sends the template text and timezone, then reads the checklist", async () => {
    const fetchMock = respond(complete);
    const request = { secretary_instructions: "You are the Secretary.", timezone: "Europe/Paris" };

    const out = await new ApiClient("https://api.test").setupCompany(request);

    expect(out).toEqual(complete);
    expect(fetchMock.mock.calls[0]?.[0]).toBe("https://api.test/api/company/setup");
    expect(fetchMock.mock.calls[0]?.[1]?.method).toBe("POST");
    expect(JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))).toEqual(request);
  });

  it("POST falls back to nothing set up for a malformed response", async () => {
    respond({ runtime_online: true, secretary_id: { id: "a" } });

    const out = await new ApiClient("https://api.test").setupCompany({ secretary_instructions: "x" });

    expect(out).toEqual(FALLBACK_COMPANY_SETUP_READINESS);
  });

  it("POST reads a Secretary without a runtime as not set up, and tolerates an older server that omits the field", async () => {
    respond({ ...complete, secretary_runtime_bound: false, ready: false });
    const unbound = await new ApiClient("https://api.test").setupCompany({ secretary_instructions: "x" });
    expect(unbound.secretary_runtime_bound).toBe(false);
    expect(unbound.ready).toBe(false);

    respond({ runtime_online: true, secretary_id: "agent-1" });
    const older = await new ApiClient("https://api.test").setupCompany({ secretary_instructions: "x" });
    expect(older.secretary_runtime_bound).toBe(false);
  });
});

describe("buildCompanySetupRequest", () => {
  const secretary = AGENT_INSTRUCTION_TEMPLATES.find((t) => t.id === "secretary")!;

  it("sends the secretary template text, so every caller creates the same Secretary", () => {
    expect(buildCompanySetupRequest("Europe/Paris").secretary_instructions).toBe(secretary.instructions);
  });

  it("uses the timezone it is given", () => {
    expect(buildCompanySetupRequest("Asia/Tokyo")).toMatchObject({ timezone: "Asia/Tokyo" });
  });

  it("asks for the instruction update only when the caller chooses it", () => {
    expect(buildCompanySetupRequest("Asia/Tokyo")).not.toHaveProperty("update_secretary_instructions");
    expect(buildCompanySetupRequest("Asia/Tokyo", { updateInstructions: true })).toMatchObject({
      update_secretary_instructions: true,
    });
  });

  it("uses the browser's timezone when none is given", () => {
    expect(buildCompanySetupRequest()).toMatchObject({
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    });
  });
});
