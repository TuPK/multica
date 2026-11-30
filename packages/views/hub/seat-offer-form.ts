import type { SeatOfferBudgetPeriod } from "@delegora/core/durable/seat-offers";

// Pure input rules for the seat offer forms. They mirror the server limits in
// server/internal/service/durable_seat_offer_fork.go so a form cannot send what the server refuses.

export const SEAT_OFFER_NAME_MAX = 100;
export const SEAT_OFFER_ROLE_MAX = 300;
export const SEAT_OFFER_WORK_CLASS_MAX = 200;
export const SEAT_OFFER_OUTCOME_MAX = 2000;
export const SEAT_OFFER_RATIONALE_MAX = 2000;

/** Select value that means "not set" for the optional runtime and envelope levels. */
export const SEAT_OFFER_UNSET = "unset";

const MICROS_PER_USD = 1_000_000;

export type ProposedBudget = { amount_micros: number; period: SeatOfferBudgetPeriod };
export type ProposedEnvelope = { floor_level: number; ceiling_level: number };

/** Reads the budget as USD text. Empty means no proposed budget; anything else must be a non-negative amount. */
export function parseBudgetInput(
  amountText: string,
  period: SeatOfferBudgetPeriod,
): { valid: true; budget: ProposedBudget | null } | { valid: false } {
  const trimmed = amountText.trim();
  if (trimmed === "") return { valid: true, budget: null };
  const usd = Number(trimmed);
  if (!Number.isFinite(usd) || usd < 0) return { valid: false };
  const micros = Math.round(usd * MICROS_PER_USD);
  if (!Number.isSafeInteger(micros)) return { valid: false };
  return { valid: true, budget: { amount_micros: micros, period } };
}

/** Reads the autonomy envelope. Both levels unset means none; otherwise both are needed, 0 to 3, floor <= ceiling. */
export function parseEnvelopeInput(
  floorText: string,
  ceilingText: string,
): { valid: true; envelope: ProposedEnvelope | null } | { valid: false } {
  const floorSet = floorText !== SEAT_OFFER_UNSET;
  const ceilingSet = ceilingText !== SEAT_OFFER_UNSET;
  if (!floorSet && !ceilingSet) return { valid: true, envelope: null };
  if (!floorSet || !ceilingSet) return { valid: false };
  const floor = Number(floorText);
  const ceiling = Number(ceilingText);
  const levelsOk = [floor, ceiling].every((n) => Number.isInteger(n) && n >= 0 && n <= 3);
  if (!levelsOk || floor > ceiling) return { valid: false };
  return { valid: true, envelope: { floor_level: floor, ceiling_level: ceiling } };
}

/**
 * Reads the candidate's attestation text. Empty means none. Otherwise it must be one JSON object;
 * a bad document is refused here, before the server sees it.
 */
export function parseAttestationInput(
  text: string,
): { valid: true; document: AttestationObject | null } | { valid: false } {
  const trimmed = text.trim();
  if (trimmed === "") return { valid: true, document: null };
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return { valid: false };
  }
  return isAttestationObject(parsed) ? { valid: true, document: parsed } : { valid: false };
}

type AttestationObject = Record<string, unknown>;

function isAttestationObject(value: unknown): value is AttestationObject {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}
