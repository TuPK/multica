/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderWithI18n } from "../../test/i18n";
import { AgentEvolutionPanel } from "./agent-evolution-panel";
import type { AgentEvolution } from "@delegora/core/durable/evolution";

const evolution = vi.hoisted(() => ({ data: undefined as AgentEvolution | undefined }));

vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/durable/evolution", () => ({
  useAgentEvolution: () => ({ data: evolution.data, isPending: false, isError: false }),
}));
vi.mock("@delegora/core/durable/track-records", () => ({
  useTrackRecords: () => ({ data: [], isPending: false, isError: false }),
}));

function emptyEvolution(): AgentEvolution {
  return {
    agent_id: "a-1",
    since: "2026-09-21T00:00:00Z",
    weeks: 12,
    totals: { settled: 0, pass: 0, partial: 0, fail: 0, unverified: 0, pass_rate: null },
    series: [],
    projects: [],
    recurring: [],
    works: [],
    steps: {
      status: "insufficient",
      settled: 0,
      first_pass_rate: null,
      loops_per_story: null,
      tokens_per_accepted_story: null,
      projects: [],
      top_codes: [],
    },
  };
}

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={client}>
      <AgentEvolutionPanel agentId="a-1" />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  evolution.data = undefined;
});

describe("AgentEvolutionPanel", () => {
  it("lists each settled work with its verdict and cost, and each repeated failure with its count", () => {
    evolution.data = {
      ...emptyEvolution(),
      totals: { settled: 2, pass: 1, partial: 0, fail: 1, unverified: 0, pass_rate: 0.5 },
      works: [
        {
          outcome_id: "o-1",
          issue_id: "i-1",
          issue_title: "Write the onboarding email",
          verdict: "pass",
          cost_micros: 1_500_000,
          settled_at: "2026-12-08T10:00:00Z",
        },
      ],
      recurring: [
        {
          title: "Lesson: Write the spec",
          work_class: "general",
          verdict: "fail",
          fail_cause: "criteria",
          failed_checks: ["tests pass"],
          occurrences: 3,
          first_seen_at: "2026-12-01T00:00:00Z",
          last_seen_at: "2026-12-09T00:00:00Z",
        },
      ],
    };
    renderPanel();

    const works = screen.getByRole("heading", { name: /recent settled work/i }).parentElement!;
    expect(within(works).getByText("Write the onboarding email")).toBeTruthy();
    expect(within(works).getByText(/\$1\.5/)).toBeTruthy();

    const repeated = screen.getByRole("heading", { name: /repeated failures/i }).parentElement!;
    expect(within(repeated).getByText("Lesson: Write the spec")).toBeTruthy();
    expect(within(repeated).getByText(/3 times/)).toBeTruthy();
    expect(within(repeated).getByText(/tests pass/)).toBeTruthy();
  });

  it("says so when nothing has settled, without showing a zero pass rate", () => {
    evolution.data = emptyEvolution();
    renderPanel();
    expect(screen.getByText("No settled work in this window.")).toBeTruthy();
    expect(screen.getByText("No failure has been recorded yet.")).toBeTruthy();
  });
  it("shows the work steps: status, first-attempt pass rate, projects and the top reasons", () => {
    evolution.data = {
      ...emptyEvolution(),
      totals: { settled: 5, pass: 3, partial: 1, fail: 1, unverified: 0, pass_rate: 0.7 },
      steps: {
        status: "watch",
        settled: 5,
        first_pass_rate: 0.5,
        loops_per_story: 0.2,
        tokens_per_accepted_story: 300,
        projects: [
          {
            project_id: "p-1",
            title: "Shop",
            settled: 5,
            pass: 3,
            partial: 1,
            fail: 1,
            pass_rate: 0.7,
            first_settled_at: "2026-12-01T00:00:00Z",
            last_settled_at: "2026-12-09T00:00:00Z",
          },
        ],
        top_codes: [{ code: "missing_test", count: 2 }],
      },
    };
    renderPanel();

    const steps = screen.getByRole("region", { name: /work steps/i });
    expect(within(steps).getByText("Needs attention")).toBeTruthy();
    expect(within(steps).getByText("50%")).toBeTruthy();
    expect(within(steps).getByText("0.2")).toBeTruthy();
    expect(within(steps).getByText("Shop")).toBeTruthy();
    expect(within(steps).getByText("Missing test")).toBeTruthy();
    expect(within(steps).getByText("2 times")).toBeTruthy();
  });

  it("says the steps are not enough yet when fewer than five have settled", () => {
    evolution.data = {
      ...emptyEvolution(),
      totals: { settled: 1, pass: 1, partial: 0, fail: 0, unverified: 0, pass_rate: 1 },
      steps: { ...emptyEvolution().steps, status: "insufficient", settled: 1, first_pass_rate: 1 },
    };
    renderPanel();
    const steps = screen.getByRole("region", { name: /work steps/i });
    expect(within(steps).getByText("Not enough data yet")).toBeTruthy();
    expect(within(steps).getByText("No reason recorded yet.")).toBeTruthy();
  });
});
