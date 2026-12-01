import { useMutation } from "@tanstack/react-query";
import { api } from "../api";

/**
 * Asks the machine behind a runtime whether a typed folder path is usable.
 * Nothing is cached: every call is a new question to the daemon, so the result
 * is returned to the caller and never stored in Query.
 */
export function useValidateRuntimeLocalDirectory() {
  return useMutation({
    mutationFn: ({ runtimeId, path }: { runtimeId: string; path: string }) =>
      api.validateRuntimeLocalDirectory(runtimeId, path),
  });
}
