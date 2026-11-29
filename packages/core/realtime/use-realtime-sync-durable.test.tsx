/** @vitest-environment jsdom */
import { QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { WSClient } from "../api/ws-client";
import { governanceKeys } from "../governance/queries";
import { effectKeys } from "../durable/effects/queries";
import { intentKeys } from "../durable/intents/queries";
import { outcomeKeys } from "../durable/outcomes/queries";
import { trackRecordKeys } from "../durable/track-records/queries";
import { createQueryClient } from "../query-client";
import { useRealtimeSync, type RealtimeSyncStores } from "./use-realtime-sync";

vi.mock("../platform/workspace-storage", () => ({
  getCurrentWsId: () => "ws-1",
  getCurrentSlug: () => "test-ws",
  createWorkspaceAwareStorage: (adapter: unknown) => adapter,
  registerForWorkspaceRehydration: () => {},
}));
vi.mock("../paths", () => ({
  useHasOnboarded: () => true,
  resolvePostAuthDestination: () => "/",
}));

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

// The durable notices of spec 14.5 carry an id and an action, and the client only
// invalidates. A notice with a missing or null payload must still refresh its workspace,
// because nothing in the payload is read.
describe("useRealtimeSync — durable notices (spec 14.5)", () => {
  const cases: Array<{ name: string; message: { type: string; payload: unknown }; key: () => readonly unknown[] }> = [
    { name: "a full settled notice", message: { type: "outcome:changed", payload: { outcome_id: "o1", action: "settled" } }, key: () => outcomeKeys.detail("ws-1", "o1") },
    { name: "an outcome notice with a null payload", message: { type: "outcome:changed", payload: null }, key: () => outcomeKeys.detail("ws-1", "o1") },
    { name: "an intent notice with an empty payload", message: { type: "effect_intent:changed", payload: {} }, key: () => intentKeys.list("ws-1", "pending") },
    { name: "an attention notice without a subject", message: { type: "attention:changed", payload: { action: "answered" } }, key: () => governanceKeys.attention("ws-1") },
    { name: "a track record notice with a non-object payload", message: { type: "track_record:changed", payload: "not an object" }, key: () => trackRecordKeys.list("ws-1", {}) },
  ];

  it.each(cases)("invalidates the workspace query for $name", ({ message, key }) => {
    const qc = createQueryClient();
    const other = outcomeKeys.detail("ws-2", "o1");
    const effects = effectKeys.list("ws-1", {});
    for (const k of [key(), other, effects]) qc.setQueryData(k, { seeded: true });

    let any: ((msg: { type: string; payload: unknown }) => void) | undefined;
    const ws = {
      on: () => () => {},
      onAny: (handler: (msg: { type: string; payload: unknown }) => void) => {
        any = handler;
        return () => {};
      },
      onReconnect: () => () => {},
    } as unknown as WSClient;
    const stores = { authStore: { getState: () => ({ user: { id: "u1" } }) } } as unknown as RealtimeSyncStores;
    function Wrapper({ children }: { children: ReactNode }) {
      return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
    }
    vi.spyOn(document, "hasFocus").mockReturnValue(true);
    renderHook(() => useRealtimeSync(ws, stores), { wrapper: Wrapper });

    act(() => {
      any!(message);
      vi.advanceTimersByTime(150);
    });

    expect(qc.getQueryState(key())?.isInvalidated).toBe(true);
    expect(qc.getQueryState(other)?.isInvalidated).toBe(false);
    expect(qc.getQueryState(effects)?.isInvalidated).toBe(message.type === "effect_intent:changed");
  });
});
