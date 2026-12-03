import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";

export const zaloKeys = {
  all: (wsId: string) => ["zalo", wsId] as const,
  installations: (wsId: string) =>
    [...zaloKeys.all(wsId), "installations"] as const,
};

export const zaloInstallationsOptions = (wsId: string, enabled = true) =>
  queryOptions({
    queryKey: zaloKeys.installations(wsId),
    queryFn: () => api.listZaloInstallations(wsId),
    enabled: Boolean(wsId) && enabled,
  });
