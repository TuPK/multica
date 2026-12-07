import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, api } from "../api";
import { credentialKeys } from "./queries.fork";
import type { DeclareCredentialInput } from "./schemas.fork";

// A credential the server refuses to sign with: a sign-off that needs a member who holds the right kind.
export function isSignoffRequired(err: unknown): boolean {
  return err instanceof ApiError && typeof err.body === "object" && err.body !== null && (err.body as { code?: unknown }).code === "signoff_required";
}

function useInvalidateCredentials(wsId: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: credentialKeys.all(wsId) });
}

export function useDeclareCredential(wsId: string) {
  const invalidate = useInvalidateCredentials(wsId);
  return useMutation({
    mutationFn: (input: DeclareCredentialInput) => api.declareCredential(wsId, input),
    onSuccess: invalidate,
  });
}

export function useConfirmCredential(wsId: string) {
  const invalidate = useInvalidateCredentials(wsId);
  return useMutation({
    mutationFn: (credentialId: string) => api.confirmCredential(wsId, credentialId),
    onSuccess: invalidate,
  });
}

export function useRevokeCredential(wsId: string) {
  const invalidate = useInvalidateCredentials(wsId);
  return useMutation({
    mutationFn: (credentialId: string) => api.revokeCredential(wsId, credentialId),
    onSuccess: invalidate,
  });
}
