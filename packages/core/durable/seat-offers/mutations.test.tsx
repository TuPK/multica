// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  useApplySeatOffer,
  useCreateSeatOffer,
  useHireSeatOffer,
  type CreateSeatOfferRequest,
} from "./mutations";

const { request } = vi.hoisted(() => ({ request: vi.fn() }));
vi.mock("../../api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../api")>()),
  api: { request },
}));

const offerRow = {
  id: "o-1",
  workspace_id: "ws-1",
  name: "Chăm sóc khách hàng",
  squad_id: "sq-1",
  runtime_id: null,
  status: "open",
};

const createBody: CreateSeatOfferRequest = {
  name: "Chăm sóc khách hàng",
  role: "",
  work_class: "area:support",
  squad_id: "sq-1",
  runtime_id: "",
  outcome_criteria: "",
  rationale: "Cần thêm người",
  proposed_budget: { amount_micros: 5_000_000, period: "month" },
  proposed_envelope: null,
};

function setup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const invalidate = vi.spyOn(qc, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return { invalidate, wrapper };
}

function bodyOf(n: number): unknown {
  const init = request.mock.calls[n]?.[1] as { body?: string } | undefined;
  return JSON.parse(init?.body ?? "null");
}

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

afterEach(() => {
  cleanup();
  request.mockReset();
});

describe("useCreateSeatOffer", () => {
  it("posts the offer and invalidates the workspace seat offer queries on settle", async () => {
    request.mockResolvedValueOnce(offerRow);
    const { wrapper, invalidate } = setup();
    const { result } = renderHook(() => useCreateSeatOffer("ws-1"), { wrapper });

    let created: unknown;
    await act(async () => {
      created = await result.current.mutateAsync(createBody);
    });

    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers", expect.objectContaining({ method: "POST" }));
    expect(bodyOf(0)).toEqual(createBody);
    expect(created).toMatchObject({ id: "o-1", status: "open" });
    expect(invalidate).toHaveBeenCalledWith(expect.objectContaining({ queryKey: ["durable", "ws-1", "seat-offers"] }));
  });

  it("returns null for a malformed created body and still refreshes the list", async () => {
    request.mockResolvedValueOnce({ unexpected: true });
    const { wrapper, invalidate } = setup();
    const { result } = renderHook(() => useCreateSeatOffer("ws-1"), { wrapper });

    let created: unknown = "unset";
    await act(async () => {
      created = await result.current.mutateAsync(createBody);
    });

    expect(created).toBeNull();
    expect(invalidate).toHaveBeenCalledWith(expect.objectContaining({ queryKey: ["durable", "ws-1", "seat-offers"] }));
  });

  it("still invalidates when the caller unmounts before the request settles", async () => {
    const reply = deferred<unknown>();
    request.mockReturnValueOnce(reply.promise);
    const { wrapper, invalidate } = setup();
    const { result, unmount } = renderHook(() => useCreateSeatOffer("ws-1"), { wrapper });

    let pending: Promise<unknown> | undefined;
    act(() => {
      pending = result.current.mutateAsync(createBody);
    });
    unmount();

    await act(async () => {
      reply.resolve(offerRow);
      await pending;
    });

    expect(invalidate).toHaveBeenCalledWith(expect.objectContaining({ queryKey: ["durable", "ws-1", "seat-offers"] }));
  });
});

describe("useApplySeatOffer", () => {
  it("posts the application to the offer's apply route and reads the verification result", async () => {
    request.mockResolvedValueOnce({
      proposal_id: "p-1",
      offer_id: "o-1",
      status: "pending",
      attestation_verified: true,
    });
    const { wrapper } = setup();
    const { result } = renderHook(() => useApplySeatOffer(), { wrapper });

    const attestation = { format: "ocf-attestation/1" };
    let applied: unknown;
    await act(async () => {
      applied = await result.current.mutateAsync({
        offerId: "o-1",
        body: { template_ref: "hub:skill-a@1.0.0", runtime_id: "rt-1", attestation },
      });
    });

    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers/o-1/apply", expect.objectContaining({ method: "POST" }));
    expect(bodyOf(0)).toEqual({ template_ref: "hub:skill-a@1.0.0", runtime_id: "rt-1", attestation });
    expect(applied).toMatchObject({ proposal_id: "p-1", attestation_verified: true });
  });

  it("reads a malformed apply body as not confirmed, never as verified", async () => {
    request.mockResolvedValueOnce({ attestation_verified: true });
    const { wrapper } = setup();
    const { result } = renderHook(() => useApplySeatOffer(), { wrapper });

    let applied: unknown = "unset";
    await act(async () => {
      applied = await result.current.mutateAsync({ offerId: "o-1", body: { template_ref: "hub:a@1", runtime_id: "" } });
    });

    expect(applied).toBeNull();
  });
});

describe("useHireSeatOffer", () => {
  it("posts the hire to the offer's hire route with the application body", async () => {
    request.mockResolvedValueOnce({
      proposal_id: "p-9",
      offer_id: "o-1",
      status: "pending",
      attestation_verified: false,
    });
    const { wrapper } = setup();
    const { result } = renderHook(() => useHireSeatOffer(), { wrapper });

    let hired: unknown;
    await act(async () => {
      hired = await result.current.mutateAsync({
        offerId: "o-1",
        body: { template_ref: "hub:skill-a@1.0.0", runtime_id: "rt-1" },
      });
    });

    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers/o-1/hire", expect.objectContaining({ method: "POST" }));
    expect(bodyOf(0)).toEqual({ template_ref: "hub:skill-a@1.0.0", runtime_id: "rt-1" });
    expect(hired).toMatchObject({ proposal_id: "p-9", attestation_verified: false });
  });

  it("reads a malformed hire reply as not confirmed", async () => {
    request.mockResolvedValueOnce({ status: "pending" });
    const { wrapper } = setup();
    const { result } = renderHook(() => useHireSeatOffer(), { wrapper });

    let hired: unknown = "unset";
    await act(async () => {
      hired = await result.current.mutateAsync({ offerId: "o-1", body: { template_ref: "hub:a@1", runtime_id: "" } });
    });

    expect(hired).toBeNull();
  });
});
