// @vitest-environment node
import { describe, expect, it } from "vitest";
import {
  parseAttestationInput,
  parseBudgetInput,
  parseEnvelopeInput,
  SEAT_OFFER_UNSET,
} from "./seat-offer-form";

describe("parseBudgetInput", () => {
  it("leaves the budget unproposed when the amount is blank", () => {
    expect(parseBudgetInput("", "month")).toEqual({ valid: true, budget: null });
    expect(parseBudgetInput("   ", "week")).toEqual({ valid: true, budget: null });
  });

  it("converts a USD amount to micros with the chosen period", () => {
    expect(parseBudgetInput("12.5", "quarter")).toEqual({
      valid: true,
      budget: { amount_micros: 12_500_000, period: "quarter" },
    });
    expect(parseBudgetInput("0", "month")).toEqual({
      valid: true,
      budget: { amount_micros: 0, period: "month" },
    });
  });

  it("refuses negative, non-numeric and non-finite amounts", () => {
    expect(parseBudgetInput("-1", "month")).toEqual({ valid: false });
    expect(parseBudgetInput("abc", "month")).toEqual({ valid: false });
    expect(parseBudgetInput("Infinity", "month")).toEqual({ valid: false });
  });
});

describe("parseEnvelopeInput", () => {
  it("is absent when both levels are unset", () => {
    expect(parseEnvelopeInput(SEAT_OFFER_UNSET, SEAT_OFFER_UNSET)).toEqual({ valid: true, envelope: null });
  });

  it("needs both levels, with floor no higher than ceiling and both within 0 to 3", () => {
    expect(parseEnvelopeInput("1", "2")).toEqual({
      valid: true,
      envelope: { floor_level: 1, ceiling_level: 2 },
    });
    expect(parseEnvelopeInput("1", SEAT_OFFER_UNSET)).toEqual({ valid: false });
    expect(parseEnvelopeInput(SEAT_OFFER_UNSET, "2")).toEqual({ valid: false });
    expect(parseEnvelopeInput("3", "1")).toEqual({ valid: false });
    expect(parseEnvelopeInput("0", "4")).toEqual({ valid: false });
  });
});

describe("parseAttestationInput", () => {
  it("reads blank text as no attestation", () => {
    expect(parseAttestationInput("")).toEqual({ valid: true, document: null });
    expect(parseAttestationInput("  \n ")).toEqual({ valid: true, document: null });
  });

  it("accepts one JSON object", () => {
    expect(parseAttestationInput('{"format":"ocf-attestation/1"}')).toEqual({
      valid: true,
      document: { format: "ocf-attestation/1" },
    });
  });

  it("refuses text that is not JSON, and JSON that is not an object", () => {
    expect(parseAttestationInput("{not json")).toEqual({ valid: false });
    expect(parseAttestationInput("[1,2]")).toEqual({ valid: false });
    expect(parseAttestationInput("null")).toEqual({ valid: false });
    expect(parseAttestationInput('"text"')).toEqual({ valid: false });
  });
});
