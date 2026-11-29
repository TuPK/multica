import type { QueryClient } from "@tanstack/react-query";
import { effectKeys } from "./effects/queries";
import { intentKeys } from "./intents/queries";
import { outcomeKeys } from "./outcomes/queries";
import { trackRecordKeys } from "./track-records/queries";
import { governanceKeys } from "../governance/queries";

/**
 * Realtime refreshers for the durable program (durable spec 14.5). The server's
 * outcome:*, effect_intent:*, attention:* and track_record:* notices carry an id and an
 * action, and nothing else. Each refresher only invalidates the workspace's queries of its
 * kind: the rows on screen re-read from the server, and no notice content is written into
 * a store. Each one reads the workspace from the route, so a notice for another workspace
 * refreshes nothing here.
 *
 * The keys below each start with "durable" and the workspace id, as the query modules do.
 */
export function durableRefreshers(qc: QueryClient, currentWsId: () => string | null): Record<string, () => void> {
  return {
    outcome: () => {
      const wsId = currentWsId();
      if (!wsId) return;
      qc.invalidateQueries({ queryKey: outcomeKeys.all(wsId) });
      // Acceptance criteria of an outcome's issue are read under their own prefix.
      qc.invalidateQueries({ queryKey: ["durable", wsId, "criteria"] });
    },
    effect_intent: () => {
      const wsId = currentWsId();
      if (!wsId) return;
      qc.invalidateQueries({ queryKey: intentKeys.all(wsId) });
      // An approved intent writes the effect event the effect log lists.
      qc.invalidateQueries({ queryKey: effectKeys.all(wsId) });
    },
    attention: () => {
      const wsId = currentWsId();
      if (!wsId) return;
      qc.invalidateQueries({ queryKey: governanceKeys.attention(wsId) });
      qc.invalidateQueries({ queryKey: governanceKeys.attentionQueued(wsId) });
    },
    track_record: () => {
      const wsId = currentWsId();
      if (!wsId) return;
      qc.invalidateQueries({ queryKey: trackRecordKeys.all(wsId) });
      // A pair's mode moves a squad's envelope at once (spec 3.4).
      qc.invalidateQueries({ queryKey: ["durable", wsId, "envelope"] });
    },
  };
}
