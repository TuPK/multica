import { useMutation } from "@tanstack/react-query";
import { api } from "../api";
import type { ExtendUserTrialsInput, TrialExtensionResult } from "../api/schemas.fork";

/**
 * Adds days to the trial of one or more accounts. The server decides who may
 * extend which account and refuses the rest with a stable error code (see
 * errorCode in ../api/client). Nothing cached is patched: the extended accounts'
 * own profile moves only on their next refresh.
 */
export function useExtendUserTrials() {
  return useMutation<TrialExtensionResult, Error, ExtendUserTrialsInput>({
    mutationFn: (input) => api.extendUserTrials(input),
  });
}
