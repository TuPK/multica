import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "../../api";
import { toQueryString } from "../query-string";
import { parseSeatOffers, type SeatOfferStatus } from "./schemas";

// Every key starts with "durable" and the workspace id (the Hub org this workspace posts to).
export const seatOfferKeys = {
  all: (wsId: string) => ["durable", wsId, "seat-offers"] as const,
  list: (wsId: string, status: SeatOfferStatus | "") =>
    [...seatOfferKeys.all(wsId), "list", status || "all"] as const,
};

/** Seat offers on the Hub org (GET /api/hub/seat-offers), optionally one status only. */
export function seatOfferListOptions(wsId: string, status: SeatOfferStatus | "" = "", enabled = true) {
  return queryOptions({
    queryKey: seatOfferKeys.list(wsId, status),
    queryFn: async () =>
      parseSeatOffers(
        await api.request(`/api/hub/seat-offers${toQueryString({ status })}`),
        "GET /api/hub/seat-offers",
      ),
    enabled: enabled && !!wsId,
  });
}

export function useSeatOfferList(wsId: string, status: SeatOfferStatus | "" = "", enabled = true) {
  return useQuery(seatOfferListOptions(wsId, status, enabled));
}
