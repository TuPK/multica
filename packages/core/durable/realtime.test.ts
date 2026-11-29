// @vitest-environment node
import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";
import { governanceKeys } from "../governance/queries";
import { effectKeys } from "./effects/queries";
import { intentKeys } from "./intents/queries";
import { outcomeKeys } from "./outcomes/queries";
import { durableRefreshers } from "./realtime";
import { trackRecordKeys } from "./track-records/queries";

// The keys each durable notice kind owns, for one workspace.
const ownKeys: Record<string, (ws: string) => ReadonlyArray<readonly unknown[]>> = {
  outcome: (ws) => [outcomeKeys.detail(ws, "o1"), ["durable", ws, "criteria", "issue-1"]],
  effect_intent: (ws) => [intentKeys.list(ws, "pending"), effectKeys.list(ws, {})],
  attention: (ws) => [governanceKeys.attention(ws), governanceKeys.attentionQueued(ws)],
  track_record: (ws) => [trackRecordKeys.list(ws, {}), ["durable", ws, "envelope", "squad-1"]],
};

function seed(keys: ReadonlyArray<readonly unknown[]>): QueryClient {
  const qc = new QueryClient();
  for (const key of keys) qc.setQueryData(key, { seeded: true });
  return qc;
}

function isInvalidated(qc: QueryClient, key: readonly unknown[]): boolean {
  return qc.getQueryState(key)?.isInvalidated === true;
}

const allKeys = (wsIds: string[]) =>
  Object.values(ownKeys).flatMap((keys) => wsIds.flatMap((ws) => keys(ws)));

describe("durableRefreshers", () => {
  it.each(Object.keys(ownKeys))(
    "%s invalidates the workspace's own keys and no other kind or workspace",
    (kind) => {
      const qc = seed(allKeys(["ws-1", "ws-2"]));
      durableRefreshers(qc, () => "ws-1")[kind]!();

      for (const key of ownKeys[kind]!("ws-1")) expect(isInvalidated(qc, key)).toBe(true);
      for (const key of ownKeys[kind]!("ws-2")) expect(isInvalidated(qc, key)).toBe(false);
      for (const other of Object.keys(ownKeys).filter((k) => k !== kind)) {
        for (const key of ownKeys[other]!("ws-1")) expect(isInvalidated(qc, key)).toBe(false);
      }
    },
  );

  it("writes nothing into the cache, only marks queries stale", () => {
    const qc = seed(allKeys(["ws-1"]));
    const setData = vi.spyOn(qc, "setQueryData");

    durableRefreshers(qc, () => "ws-1").outcome!();

    expect(setData).not.toHaveBeenCalled();
    expect(qc.getQueryData(outcomeKeys.detail("ws-1", "o1"))).toEqual({ seeded: true });
  });

  it("does nothing when no workspace is current", () => {
    const qc = seed(allKeys(["ws-1"]));
    const refreshers = durableRefreshers(qc, () => null);

    for (const refresh of Object.values(refreshers)) refresh();

    for (const key of allKeys(["ws-1"])) expect(isInvalidated(qc, key)).toBe(false);
  });
});
