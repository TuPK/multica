import {
  queryOptions,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "../api";
import type { UpdateZaloJobNoticePreferenceRequest } from "./schema";

export const zaloKeys = {
  all: (wsId: string) => ["zalo", wsId] as const,
  installations: (wsId: string) =>
    [...zaloKeys.all(wsId), "installations"] as const,
  jobNoticePreference: (wsId: string) =>
    [...zaloKeys.all(wsId), "job-notice-preference"] as const,
};

export const zaloInstallationsOptions = (wsId: string, enabled = true) =>
  queryOptions({
    queryKey: zaloKeys.installations(wsId),
    queryFn: () => api.listZaloInstallations(wsId),
    enabled: Boolean(wsId) && enabled,
  });

export const zaloJobNoticePreferenceOptions = (wsId: string, enabled = true) =>
  queryOptions({
    queryKey: zaloKeys.jobNoticePreference(wsId),
    queryFn: () => api.getJobNoticePreference(wsId),
    enabled: Boolean(wsId) && enabled,
  });

export function useUpdateZaloJobNoticePreference(wsId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: UpdateZaloJobNoticePreferenceRequest) =>
      api.updateJobNoticePreference(wsId, body),
    onSuccess: (data) => {
      queryClient.setQueryData(zaloKeys.jobNoticePreference(wsId), data);
      void queryClient.invalidateQueries({
        queryKey: zaloKeys.jobNoticePreference(wsId),
      });
    },
  });
}
