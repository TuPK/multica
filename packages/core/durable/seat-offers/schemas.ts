import { z } from "zod";
import { parseWithFallback } from "../../api/schema";
import { bool, enumOr, listOfItems, nullableStr, str } from "../schema-helpers";

// Response shapes of the seat offer routes (durable spec 13.3, server
// durable_seat_offer_fork.go): GET/POST /api/hub/seat-offers, POST .../{id}/apply.
// The server sends no attestation status on an offer; the apply result carries it.

export const SEAT_OFFER_STATUSES = ["open", "closed"] as const;
export const SEAT_OFFER_BUDGET_PERIODS = ["week", "month", "quarter"] as const;

export type SeatOfferStatus = (typeof SEAT_OFFER_STATUSES)[number];
export type SeatOfferBudgetPeriod = (typeof SEAT_OFFER_BUDGET_PERIODS)[number];

const SeatOfferBudgetSchema = z
  .object({
    amount_micros: z.number().int().min(0),
    period: enumOr(SEAT_OFFER_BUDGET_PERIODS, "month"),
  })
  .loose()
  .nullable()
  .catch(null)
  .default(null);

const SeatOfferEnvelopeSchema = z
  .object({
    floor_level: z.number().int().min(0).max(3),
    ceiling_level: z.number().int().min(0).max(3),
  })
  .loose()
  .nullable()
  .catch(null)
  .default(null);

// An unknown status reads as closed, so a fallback never offers an application.
export const SeatOfferSchema = z
  .object({
    id: z.string().min(1),
    workspace_id: str,
    name: str,
    role: str,
    work_class: str,
    squad_id: str,
    runtime_id: nullableStr,
    outcome_criteria: str,
    proposed_budget: SeatOfferBudgetSchema,
    proposed_envelope: SeatOfferEnvelopeSchema,
    rationale: str,
    status: enumOr(SEAT_OFFER_STATUSES, "closed"),
    created_by: str,
    created_at: str,
  })
  .loose();

const SeatOfferListSchema = z
  .object({
    offers: listOfItems(SeatOfferSchema),
  })
  .loose();

// The filed hire proposal. attestation_verified is true only when the server says so.
export const SeatOfferApplyResultSchema = z
  .object({
    proposal_id: z.string().min(1),
    offer_id: str,
    status: str,
    attestation_verified: bool,
  })
  .loose();

export type SeatOffer = z.infer<typeof SeatOfferSchema>;
export type SeatOfferApplyResult = z.infer<typeof SeatOfferApplyResultSchema>;

/** Parses the offer list. Malformed offers are dropped one by one; a bad body is an empty list. */
export function parseSeatOffers(raw: unknown, endpoint: string): SeatOffer[] {
  return parseWithFallback<{ offers: SeatOffer[] }>(raw, SeatOfferListSchema, { offers: [] }, {
    endpoint,
  }).offers;
}

/** Parses one offer. A body without an id reads as null. */
export function parseSeatOffer(raw: unknown, endpoint: string): SeatOffer | null {
  return parseWithFallback<SeatOffer | null>(raw, SeatOfferSchema, null, { endpoint });
}

/** Parses the apply result. A body without a proposal id reads as null (not confirmed). */
export function parseSeatOfferApplyResult(raw: unknown, endpoint: string): SeatOfferApplyResult | null {
  return parseWithFallback<SeatOfferApplyResult | null>(raw, SeatOfferApplyResultSchema, null, {
    endpoint,
  });
}
