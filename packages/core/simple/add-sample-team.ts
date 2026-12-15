import {
  quickstartHasProblems,
  runSquadQuickstart,
  type QuickstartOutcome,
  type SquadQuickstartClient,
} from "../squads/quickstart";
import type { SquadTemplate } from "../squads/templates";
import type { AgentRuntime } from "../types";
import { pickRuntime } from "./start-job";

export type AddSampleTeamResult =
  | { kind: "installed"; squadId: string; outcome: QuickstartOutcome }
  | { kind: "no_machine" }
  | { kind: "failed"; outcome: QuickstartOutcome };

/**
 * Installs a sample team on an online machine the user can use. Without one it
 * installs nothing, so no assistant is created with no machine to run it. The
 * quickstart reuses assistants and the team that already exist, so asking twice
 * does not make a second team.
 */
export async function addSampleTeam(
  client: SquadQuickstartClient,
  template: SquadTemplate,
  a: { runtimes: AgentRuntime[]; userId: string },
): Promise<AddSampleTeamResult> {
  const runtimeId = pickRuntime({
    runtimes: a.runtimes,
    squadRuntimeId: null,
    userId: a.userId,
  });
  if (!runtimeId) return { kind: "no_machine" };

  const outcome = await runSquadQuickstart(client, template, {
    runtimeId,
    createWorkflow: false,
  });
  if (quickstartHasProblems(outcome) || !outcome.squad.id) {
    return { kind: "failed", outcome };
  }
  return { kind: "installed", squadId: outcome.squad.id, outcome };
}
