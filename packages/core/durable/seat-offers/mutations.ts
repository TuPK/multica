import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../../api";
import { seatOfferKeys } from "./queries";
import {
  parseSeatOffer,
  parseSeatOfferApplyResult,
  type SeatOffer,
  type SeatOfferApplyResult,
  type SeatOfferBudgetPeriod,
} from "./schemas";

export type CreateSeatOfferRequest = {
  name: string;
  role: string;
  work_class: string;
  squad_id: string;
  /** Empty when the offer does not fix a runtime; the applicant then names one. */
  runtime_id: string;
  outcome_criteria: string;
  rationale: string;
  /** amount_micros is USD * 1_000_000. Null leaves the budget unproposed. */
  proposed_budget: { amount_micros: number; period: SeatOfferBudgetPeriod } | null;
  /** Both levels 0 to 3 with floor <= ceiling, or null. */
  proposed_envelope: { floor_level: number; ceiling_level: number } | null;
};

export type ApplySeatOfferRequest = {
  template_ref: string;
  /** Empty when the offer already fixes a runtime. */
  runtime_id: string;
  /** The candidate's attestation document (a JSON object), or omitted. */
  attestation?: Record<string, unknown>;
};

/** Posts a seat offer (POST /api/hub/seat-offers). Owners and admins only; the list refreshes on settle. */
export function useCreateSeatOffer(wsId: string) {
  const qc = useQueryClient();
  return useMutation<SeatOffer | null, Error, CreateSeatOfferRequest>({
    mutationFn: async (body) =>
      parseSeatOffer(
        await api.request("/api/hub/seat-offers", {
          method: "POST",
          body: JSON.stringify(body),
        }),
        "POST /api/hub/seat-offers",
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: seatOfferKeys.all(wsId) });
    },
  });
}

/**
 * Applies to an open seat offer (POST /api/hub/seat-offers/{id}/apply). The server files a hire
 * proposal and reports whether the attestation verified; the offer itself does not change, so no
 * query is invalidated.
 */
export function useApplySeatOffer() {
  return useFileSeatOffer("apply");
}

/**
 * Hires a candidate from an open seat offer (POST /api/hub/seat-offers/{id}/hire). Owners and
 * admins only. It files the same hire proposal as an application, with the same body and reply.
 */
export function useHireSeatOffer() {
  return useFileSeatOffer("hire");
}

// Apply and hire share one body and one reply; only the route differs.
function useFileSeatOffer(action: "apply" | "hire") {
  return useMutation<SeatOfferApplyResult | null, Error, { offerId: string; body: ApplySeatOfferRequest }>({
    mutationFn: async ({ offerId, body }) =>
      parseSeatOfferApplyResult(
        await api.request(`/api/hub/seat-offers/${encodeURIComponent(offerId)}/${action}`, {
          method: "POST",
          body: JSON.stringify(body),
        }),
        `POST /api/hub/seat-offers/:id/${action}`,
      ),
  });
}
