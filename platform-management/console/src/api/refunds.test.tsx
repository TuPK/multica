import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  platformKeys,
  useCancelRefund,
  useCompleteRefund,
  useOrderRefunds,
  useRecordNoticeRefund,
  useRecordOrderRefund,
} from "./hooks";

const refund = {
  id: "ref-1",
  kind: "order_refund",
  order_id: "ord-1",
  notice_id: null,
  amount: 660000,
  currency: "vnd",
  status: "recorded",
  reason: "Wrong plan bought",
  external_ref: "",
  recorded_at: "2026-12-01T10:00:00Z",
  completed_at: null,
  canceled_at: null,
  revoke_entitlement: false,
  entitlement_revoked: false,
};

interface Call {
  method: string;
  path: string;
  body: unknown;
}

function stubFetch(routes: Record<string, () => Response>) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "http://console.test");
      const method = init?.method ?? "GET";
      calls.push({ method, path: url.pathname, body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined });
      const route = routes[`${method} ${url.pathname}`];
      return route ? route() : new Response("no route", { status: 599 });
    }),
  );
  return calls;
}

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  return { queryClient, wrapper };
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("refund hooks", () => {
  it("lists the refunds of an order and survives a malformed body", async () => {
    stubFetch({ "GET /api/platform/orders/ord-1/refunds": () => json(200, { refunds: [refund] }) });
    const first = setup();
    const { result } = renderHook(() => useOrderRefunds("ord-1"), { wrapper: first.wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.[0]).toMatchObject({ id: "ref-1", status: "recorded", amount: 660000 });

    stubFetch({ "GET /api/platform/orders/ord-1/refunds": () => json(200, { refunds: "bad" }) });
    const second = setup();
    const again = renderHook(() => useOrderRefunds("ord-1"), { wrapper: second.wrapper });
    await waitFor(() => expect(again.result.current.isSuccess).toBe(true));
    expect(again.result.current.data).toEqual([]);
  });

  it("does not read while disabled or without an order", () => {
    const calls = stubFetch({});
    const { wrapper } = setup();
    renderHook(() => useOrderRefunds("ord-1", false), { wrapper });
    renderHook(() => useOrderRefunds(null), { wrapper });
    expect(calls).toEqual([]);
  });

  it("records an order refund in minor units without a kind the server does not read", async () => {
    const calls = stubFetch({ "POST /api/platform/orders/ord-1/refunds": () => json(201, { refund }) });
    const { queryClient, wrapper } = setup();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => useRecordOrderRefund(), { wrapper });
    await act(async () => {
      const row = await result.current.mutateAsync({ orderId: "ord-1", amount: 660000, reason: "Wrong plan bought" });
      expect(row.id).toBe("ref-1");
    });
    expect(calls[0]).toEqual({
      method: "POST",
      path: "/api/platform/orders/ord-1/refunds",
      body: { amount: 660000, reason: "Wrong plan bought" },
    });
    const keys = invalidate.mock.calls.map((c) => JSON.stringify(c[0]?.queryKey));
    expect(keys).toContain(JSON.stringify(platformKeys.orders()));
  });

  it("records a notice refund on the notice route with the reference when there is one", async () => {
    const calls = stubFetch({
      "POST /api/platform/payment-notices/n-1/refunds": () =>
        json(201, { refund: { ...refund, kind: "notice_refund", order_id: null, notice_id: "n-1" } }),
    });
    const { wrapper } = setup();
    const { result } = renderHook(() => useRecordNoticeRefund(), { wrapper });
    await act(async () => {
      await result.current.mutateAsync({ noticeId: "n-1", amount: 5000, reason: "Late", externalRef: "FT-1" });
      await result.current.mutateAsync({ noticeId: "n-1", amount: 5000, reason: "Late" });
    });
    expect(calls.map((c) => c.body)).toEqual([
      { amount: 5000, reason: "Late", external_ref: "FT-1" },
      { amount: 5000, reason: "Late" },
    ]);
  });

  it("completes with the reference, sends revoke_entitlement only when asked, and reads the result", async () => {
    const calls = stubFetch({
      "POST /api/platform/refunds/ref-1/complete": () =>
        json(200, {
          refund: { ...refund, status: "completed", external_ref: "FT-9", entitlement_revoked: true },
          order_refunded: true,
          entitlement_revoked: true,
          revocation_skipped: null,
        }),
    });
    const { queryClient, wrapper } = setup();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => useCompleteRefund(), { wrapper });
    await act(async () => {
      const done = await result.current.mutateAsync({ refundId: "ref-1", externalRef: "FT-9", revokeEntitlement: true });
      expect(done).toMatchObject({ order_refunded: true, entitlement_revoked: true, revocation_skipped: null });
      await result.current.mutateAsync({ refundId: "ref-1", externalRef: "FT-9", revokeEntitlement: false, revokeReason: "Keeps using it" });
      await result.current.mutateAsync({ refundId: "ref-1", externalRef: "FT-9" });
    });
    expect(calls.map((c) => c.body)).toEqual([
      { external_ref: "FT-9", revoke_entitlement: true },
      { external_ref: "FT-9", revoke_entitlement: false, revoke_reason: "Keeps using it" },
      { external_ref: "FT-9" },
    ]);
    const keys = invalidate.mock.calls.map((c) => JSON.stringify(c[0]?.queryKey));
    expect(keys).toContain(JSON.stringify(platformKeys.workspaces()));
    expect(keys).toContain(JSON.stringify(platformKeys.orders()));
  });

  it("turns a malformed complete result into an error instead of a half-read value", async () => {
    stubFetch({ "POST /api/platform/refunds/ref-1/complete": () => json(200, { order_refunded: true }) });
    const { wrapper } = setup();
    const { result } = renderHook(() => useCompleteRefund(), { wrapper });
    await act(async () => {
      await expect(result.current.mutateAsync({ refundId: "ref-1", externalRef: "FT-9" })).rejects.toBeInstanceOf(Error);
    });
  });

  it("keeps the code of a refusal so the screen can name it", async () => {
    stubFetch({
      "POST /api/platform/refunds/ref-1/complete": () =>
        json(400, { error: "the reference of the bank transfer is required", code: "external_ref_required" }),
    });
    const { wrapper } = setup();
    const { result } = renderHook(() => useCompleteRefund(), { wrapper });
    await act(async () => {
      await expect(result.current.mutateAsync({ refundId: "ref-1", externalRef: "" })).rejects.toMatchObject({
        code: "external_ref_required",
      });
    });
  });

  it("cancels a recorded refund", async () => {
    const calls = stubFetch({
      "POST /api/platform/refunds/ref-1/cancel": () => json(200, { refund: { ...refund, status: "canceled" } }),
    });
    const { wrapper } = setup();
    const { result } = renderHook(() => useCancelRefund(), { wrapper });
    await act(async () => {
      const row = await result.current.mutateAsync({ refundId: "ref-1" });
      expect(row.status).toBe("canceled");
    });
    expect(calls[0]?.path).toBe("/api/platform/refunds/ref-1/cancel");
  });
});
