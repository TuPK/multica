import type { AgentRuntime, RuntimeProfile } from "@delegora/core/types";
import { isPendingCustomRuntime } from "./pending-runtime";
import { isManagedRuntime } from "./runtime-machines";

/**
 * Whether the viewer may delete this runtime from a list row or the machine
 * header. A managed machine's runtime is never deleted here. A runtime started
 * from a custom profile is removed by deleting its workspace profile, which
 * needs `runtime_profiles.manage` (admins, when the caller does not say); any
 * other runtime can be deleted by its owner or an admin once it has registered.
 */
export function canDeleteRuntime({
  runtime,
  profile,
  isAdmin,
  userId,
  canManageProfiles = isAdmin,
}: {
  runtime: AgentRuntime;
  profile: RuntimeProfile | null;
  isAdmin: boolean;
  userId: string | null | undefined;
  canManageProfiles?: boolean;
}): boolean {
  if (isManagedRuntime(runtime)) return false;
  if (runtime.profile_id) return canManageProfiles && !!profile;
  return (
    !isPendingCustomRuntime(runtime) &&
    (isAdmin || (!!userId && runtime.owner_id === userId))
  );
}
