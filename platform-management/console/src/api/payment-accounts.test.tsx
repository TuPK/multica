import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { platformKeys, useCreatePaymentAccount, usePaymentAccountAction, usePaymentAccounts, useVerifyPaymentAccount } from "./hooks";

const FAKE_NUMBER = "1234500067";

const account = {
  id: "pa-1",
  version: 1,
  state: "pending_activation",
  currency: "vnd",
  bank_bin: "970000",
  bank_short_name: "Test Bank",
  account_last4: "0067",
  account_masked: "****0067",
  change_reason: "First account",
  created_by: "u-1",
  approved_by: "",
  activated_by: "",
  single_admin_assumed: false,
  created_at: "2026-12-01T10:00:00Z",
  approved_at: null,
  activated_at: null,
  retired_at: null,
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

describe("payment account hooks", () => {
  it("lists the masked versions and survives a malformed body", async () => {
    stubFetch({ "GET /api/platform/payment-accounts": () => json(200, { payment_accounts: [account] }) });
    const { wrapper } = setup();
    const { result } = renderHook(() => usePaymentAccounts(), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.[0]?.account_masked).toBe("****0067");

    stubFetch({ "GET /api/platform/payment-accounts": () => json(200, { payment_accounts: "bad" }) });
    const second = setup();
    const again = renderHook(() => usePaymentAccounts(), { wrapper: second.wrapper });
    await waitFor(() => expect(again.result.current.isSuccess).toBe(true));
    expect(again.result.current.data).toEqual([]);
  });

  it("does not run when disabled", () => {
    const calls = stubFetch({});
    const { wrapper } = setup();
    renderHook(() => usePaymentAccounts(false), { wrapper });
    expect(calls).toHaveLength(0);
  });

  it("posts a new version and drops the number from the mutation cache", async () => {
    const calls = stubFetch({
      "POST /api/platform/payment-accounts": () => json(201, { payment_account: account }),
    });
    const { queryClient, wrapper } = setup();
    const { result } = renderHook(() => useCreatePaymentAccount(), { wrapper });
    await act(async () => {
      await result.current.mutateAsync({
        bank_bin: "970000",
        bank_short_name: "Test Bank",
        account_number: FAKE_NUMBER,
        account_name: "Test Holder",
        currency: "vnd",
        change_reason: "First account",
      });
    });
    expect(calls[0]?.body).toMatchObject({ account_number: FAKE_NUMBER, currency: "vnd" });
    act(() => result.current.reset());
    await waitFor(() => expect(queryClient.getMutationCache().getAll()).toHaveLength(0));
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain(FAKE_NUMBER);
  });

  it("posts the number typed again, keeps only the match and drops the number from the cache", async () => {
    const calls = stubFetch({
      "POST /api/platform/payment-accounts/pa-1/verify": () => json(200, { match: true, account_number: FAKE_NUMBER }),
    });
    const { queryClient, wrapper } = setup();
    const { result } = renderHook(() => useVerifyPaymentAccount(), { wrapper });
    let answer: unknown;
    await act(async () => {
      answer = await result.current.mutateAsync({ id: "pa-1", account_number: FAKE_NUMBER });
    });
    expect(calls[0]?.body).toEqual({ account_number: FAKE_NUMBER });
    expect(answer).toEqual({ match: true });
    act(() => result.current.reset());
    await waitFor(() => expect(queryClient.getMutationCache().getAll()).toHaveLength(0));
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain(FAKE_NUMBER);
  });

  it("rejects a verify answer the console cannot read", async () => {
    stubFetch({ "POST /api/platform/payment-accounts/pa-1/verify": () => json(200, { matched: "yes" }) });
    const { wrapper } = setup();
    const { result } = renderHook(() => useVerifyPaymentAccount(), { wrapper });
    await act(async () => {
      await expect(result.current.mutateAsync({ id: "pa-1", account_number: FAKE_NUMBER })).rejects.toMatchObject({
        code: "malformed_response",
      });
    });
  });

  it("rejects a create answer the console cannot read", async () => {
    stubFetch({ "POST /api/platform/payment-accounts": () => json(201, { unexpected: true }) });
    const { wrapper } = setup();
    const { result } = renderHook(() => useCreatePaymentAccount(), { wrapper });
    await act(async () => {
      await expect(
        result.current.mutateAsync({
          bank_bin: "970000",
          bank_short_name: "Test Bank",
          account_number: FAKE_NUMBER,
          account_name: "Test Holder",
          currency: "vnd",
          change_reason: "First account",
        }),
      ).rejects.toMatchObject({ code: "malformed_response" });
    });
  });

  it("calls the route of each action and refreshes the list", async () => {
    const calls = stubFetch({
      "POST /api/platform/payment-accounts/pa-1/approve": () =>
        json(200, { payment_account: account, pending_orders_affected: 0, single_admin_assumed: false }),
      "POST /api/platform/payment-accounts/pa-1/activate": () =>
        json(200, { payment_account: { ...account, state: "active" }, pending_orders_affected: 4, single_admin_assumed: true }),
      "POST /api/platform/payment-accounts/pa-1/retire": () =>
        json(200, { payment_account: { ...account, state: "retired" }, pending_orders_affected: 1, single_admin_assumed: false }),
    });
    const { queryClient, wrapper } = setup();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const approve = renderHook(() => usePaymentAccountAction("approve"), { wrapper });
    const activate = renderHook(() => usePaymentAccountAction("activate"), { wrapper });
    const retire = renderHook(() => usePaymentAccountAction("retire"), { wrapper });
    await act(async () => {
      await approve.result.current.mutateAsync({ id: "pa-1" });
      const activated = await activate.result.current.mutateAsync({ id: "pa-1" });
      expect(activated.pending_orders_affected).toBe(4);
      expect(activated.single_admin_assumed).toBe(true);
      await retire.result.current.mutateAsync({ id: "pa-1" });
    });
    expect(calls.map((c) => c.path)).toEqual([
      "/api/platform/payment-accounts/pa-1/approve",
      "/api/platform/payment-accounts/pa-1/activate",
      "/api/platform/payment-accounts/pa-1/retire",
    ]);
    const keys = invalidate.mock.calls.map((c) => JSON.stringify(c[0]?.queryKey));
    expect(keys).toContain(JSON.stringify(platformKeys.paymentAccounts()));
  });

  it("refreshes the list when a change is refused", async () => {
    stubFetch({
      "POST /api/platform/payment-accounts/pa-1/activate": () =>
        json(409, { error: "a newer version", code: "stale_version" }),
    });
    const { queryClient, wrapper } = setup();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => usePaymentAccountAction("activate"), { wrapper });
    await act(async () => {
      await expect(result.current.mutateAsync({ id: "pa-1" })).rejects.toMatchObject({ code: "stale_version" });
    });
    const keys = invalidate.mock.calls.map((c) => JSON.stringify(c[0]?.queryKey));
    expect(keys).toContain(JSON.stringify(platformKeys.paymentAccounts()));
  });
});
