import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "../../api";
import { parseAgentEvolution } from "./schemas";

export const evolutionKeys = {
  agent: (wsId: string, agentId: string) => ["durable", wsId, "evolution", agentId] as const,
};

/** An agent's settled work by week and by project over the last twelve weeks. */
export function agentEvolutionOptions(wsId: string, agentId: string) {
  return queryOptions({
    queryKey: evolutionKeys.agent(wsId, agentId),
    queryFn: async () =>
      parseAgentEvolution(
        await api.request(`/api/agents/${encodeURIComponent(agentId)}/evolution`),
        "GET /api/agents/:id/evolution",
      ),
    enabled: !!wsId && !!agentId,
  });
}

export function useAgentEvolution(wsId: string, agentId: string) {
  return useQuery(agentEvolutionOptions(wsId, agentId));
}
