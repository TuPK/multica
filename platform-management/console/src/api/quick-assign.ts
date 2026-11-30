import { PlatformApiError } from "./client";

/**
 * What the quick-assign dialog asks for one target tenant:
 * - "assign": the subject has no tenant, so a plain confirmation is enough.
 * - "move": the subject belongs to another tenant, so the user must confirm the move.
 * - "already": the subject already belongs to the target tenant; nothing to do.
 */
export type QuickAssignStep = "assign" | "move" | "already";

/** Decides the dialog step from the subject's current tenant id, when it is known. */
export function quickAssignStep(
  currentTenantId: string | null | undefined,
  targetTenantId: string,
): QuickAssignStep {
  if (!currentTenantId) return "assign";
  return currentTenantId === targetTenantId ? "already" : "move";
}

export type TenantConflictCode = "user_in_other_tenant" | "workspace_in_other_tenant";

/**
 * True when the API refused an assignment because the subject already belongs
 * to another tenant. Retrying with `confirm_move: true` is then the user's call.
 */
export function isTenantConflict(err: unknown, code: TenantConflictCode): boolean {
  return err instanceof PlatformApiError && err.status === 409 && err.code === code;
}
