import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { issueWorkflowKeys } from "../issue-workflows/queries";
import { issueKeys } from "../issues/queries";
import { workspaceKeys } from "../workspace/queries";
import { addSampleTeam } from "./add-sample-team";
import type { SquadTemplate } from "../squads/templates";
import type { AgentRuntime, CreateIssueRequest } from "../types";
import { startJob, type StartJobArgs, type StartJobResult } from "./start-job";

/**
 * Starts a job from a catalog card: picks a runtime, checks agent quota,
 * installs the squad if needed, creates the issue, and invalidates workspace
 * agents, squads, issue workflows, and issues on settle.
 */
export function useStartJob(wsId: string) {
  const qc = useQueryClient();
  return useMutation<StartJobResult, Error, StartJobArgs>({
    mutationFn: (args) => startJob(api, args),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: workspaceKeys.agents(wsId) });
      qc.invalidateQueries({ queryKey: workspaceKeys.squads(wsId) });
      qc.invalidateQueries({ queryKey: issueWorkflowKeys.all(wsId) });
      qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
    },
  });
}

/** Creates the issue that gives a team or an assistant one piece of work. */
export function useAssignWork(wsId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateIssueRequest) => api.createIssue(req),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
    },
  });
}

/** Installs one sample team on an online machine. See addSampleTeam. */
export function useAddSampleTeam(wsId: string, runtimes: AgentRuntime[], userId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (template: SquadTemplate) =>
      addSampleTeam(api, template, { runtimes, userId }),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: workspaceKeys.squads(wsId) });
      qc.invalidateQueries({ queryKey: workspaceKeys.agents(wsId) });
      qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
    },
  });
}
