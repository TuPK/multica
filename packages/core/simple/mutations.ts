import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { issueWorkflowKeys } from "../issue-workflows/queries";
import { issueKeys } from "../issues/queries";
import { workspaceKeys } from "../workspace/queries";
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
