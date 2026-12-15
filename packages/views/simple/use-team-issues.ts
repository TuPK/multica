"use client";

import { useQuery } from "@tanstack/react-query";
import { api } from "@delegora/core/api";
import { issueKeys } from "@delegora/core/issues/queries";

const TEAM_ISSUES_LIMIT = 200;

/**
 * Recently updated issues assigned to teams. Team status is derived from these;
 * work beyond the first page, and older finished work, is not counted.
 */
export function useTeamIssues(wsId: string) {
  return useQuery({
    queryKey: [...issueKeys.all(wsId), "simple-team"],
    queryFn: async () => {
      const res = await api.listIssues({
        assignee_types: ["squad"],
        limit: TEAM_ISSUES_LIMIT,
        sort_by: "updated_at",
        sort_direction: "desc",
      });
      return res.issues;
    },
    enabled: Boolean(wsId),
  });
}
