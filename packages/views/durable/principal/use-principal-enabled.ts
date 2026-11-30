import { useFeatureEnabled } from "@delegora/core/config";
import { DURABLE_FLAGS } from "@delegora/core/durable";

/** Whether the principal profile is on. A flag the server does not send reads as off. */
export function usePrincipalEnabled(): boolean {
  return useFeatureEnabled(DURABLE_FLAGS.principal, false);
}
