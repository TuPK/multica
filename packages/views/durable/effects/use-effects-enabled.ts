import { useFeatureEnabled } from "@delegora/core/config";
import { DURABLE_FLAGS } from "@delegora/core/durable";

/** Whether the effect log, the policy grid and the intents are on. A flag the server does not send reads as off. */
export function useEffectsEnabled(): boolean {
  return useFeatureEnabled(DURABLE_FLAGS.effects, false);
}
