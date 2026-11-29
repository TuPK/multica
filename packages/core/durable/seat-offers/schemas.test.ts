// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import { setSchemaLogger } from "../../api/schema";
import { noopLogger, type Logger } from "../../logger";
import { parseSeatOffer, parseSeatOfferApplyResult, parseSeatOffers } from "./schemas";

const offerRow = {
  id: "o-1",
  workspace_id: "ws-1",
  name: "Chăm sóc khách hàng",
  role: "Trả lời ticket",
  work_class: "area:support",
  squad_id: "sq-1",
  runtime_id: "rt-1",
  outcome_criteria: "CSAT >= 4",
  proposed_budget: { amount_micros: 5_000_000, period: "month" },
  proposed_envelope: { floor_level: 1, ceiling_level: 2 },
  rationale: "Cần thêm năng lực hỗ trợ",
  status: "open",
  created_by: "u-1",
  created_at: "2026-11-20T08:00:00Z",
};

describe("seat offer schemas", () => {
  let warn: Mock<(msg: string, ...data: unknown[]) => void>;

  beforeEach(() => {
    warn = vi.fn<(msg: string, ...data: unknown[]) => void>();
    const logger: Logger = { debug: vi.fn(), info: vi.fn(), warn, error: vi.fn() };
    setSchemaLogger(logger);
  });

  afterEach(() => {
    setSchemaLogger(noopLogger);
  });

  it("parses a full offer row", () => {
    const [offer] = parseSeatOffers({ offers: [offerRow] }, "GET /api/hub/seat-offers");
    expect(offer).toMatchObject({
      id: "o-1",
      status: "open",
      runtime_id: "rt-1",
      proposed_budget: { amount_micros: 5_000_000, period: "month" },
      proposed_envelope: { floor_level: 1, ceiling_level: 2 },
    });
    expect(warn).not.toHaveBeenCalled();
  });

  it("fills defaults for missing optional fields and reads no runtime as null", () => {
    const bare = { id: "o-2", name: "Bản tối giản", status: "open" };
    const [offer] = parseSeatOffers({ offers: [bare] }, "GET /api/hub/seat-offers");
    expect(offer).toMatchObject({
      id: "o-2",
      runtime_id: null,
      proposed_budget: null,
      proposed_envelope: null,
      work_class: "",
      rationale: "",
    });
  });

  it("reads an unknown status as closed so no application is offered", () => {
    const [offer] = parseSeatOffers({ offers: [{ ...offerRow, status: "archived" }] }, "GET");
    expect(offer?.status).toBe("closed");
  });

  it("drops offers without an id and keeps the rest of the list", () => {
    const offers = parseSeatOffers(
      { offers: [{ ...offerRow, id: "" }, offerRow, "not an offer"] },
      "GET /api/hub/seat-offers",
    );
    expect(offers.map((o) => o.id)).toEqual(["o-1"]);
  });

  it("returns an empty list for a body that is not an object with offers", () => {
    expect(parseSeatOffers(null, "GET")).toEqual([]);
    expect(parseSeatOffers("oops", "GET")).toEqual([]);
    expect(parseSeatOffers({ offers: "nope" }, "GET")).toEqual([]);
  });

  it("drops a budget with a non-integer amount or unknown period to a safe value", () => {
    const [bad] = parseSeatOffers(
      { offers: [{ ...offerRow, proposed_budget: { amount_micros: 1.5, period: "year" } }] },
      "GET",
    );
    expect(bad?.proposed_budget).toBeNull();

    const [period] = parseSeatOffers(
      { offers: [{ ...offerRow, proposed_budget: { amount_micros: 10, period: "year" } }] },
      "GET",
    );
    expect(period?.proposed_budget).toEqual({ amount_micros: 10, period: "month" });
  });

  it("returns null for a created offer body without an id", () => {
    expect(parseSeatOffer({ name: "x" }, "POST /api/hub/seat-offers")).toBeNull();
    expect(parseSeatOffer(offerRow, "POST /api/hub/seat-offers")?.id).toBe("o-1");
  });

  it("reads attestation_verified strictly: only a boolean true verifies", () => {
    const base = { proposal_id: "p-1", offer_id: "o-1", status: "pending" };
    expect(parseSeatOfferApplyResult({ ...base, attestation_verified: true }, "POST")?.attestation_verified).toBe(true);
    expect(parseSeatOfferApplyResult({ ...base, attestation_verified: "true" }, "POST")?.attestation_verified).toBe(
      false,
    );
    expect(parseSeatOfferApplyResult({ ...base }, "POST")?.attestation_verified).toBe(false);
  });

  it("treats an apply result without a proposal id as not confirmed", () => {
    expect(parseSeatOfferApplyResult({ attestation_verified: true }, "POST")).toBeNull();
    expect(parseSeatOfferApplyResult(undefined, "POST")).toBeNull();
  });
});
