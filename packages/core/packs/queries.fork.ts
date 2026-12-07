import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";

// The credentials of a workspace, read by every member. Owners and admins see every number; others see kind and status.
export const credentialKeys = {
  all: (wsId: string) => ["credentials", wsId] as const,
};

export function credentialsOptions(wsId: string) {
  return queryOptions({
    queryKey: credentialKeys.all(wsId),
    queryFn: () => api.listCredentials(wsId),
    enabled: wsId !== "",
  });
}
