// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Issue, IssueFlowState, IssueFlowTask } from "@delegora/core/types";
import { renderWithI18n } from "../test/i18n";
import { GateChecks } from "./gate-checks";

const mocks = vi.hoisted(() => ({
  getIssueFlow: vi.fn(),
  listChildIssues: vi.fn(),
}));

vi.mock("@delegora/core/api", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/api")>(
    "@delegora/core/api",
  );
  return {
    ...actual,
    api: {
      ...actual.api,
      getIssueFlow: mocks.getIssueFlow,
      listChildIssues: mocks.listChildIssues,
    },
  };
});

function gateTask(overrides: Partial<IssueFlowTask>): IssueFlowTask {
  return {
    issue_id: "sub-1",
    identifier: "MUL-42",
    step: "review",
    task: "docs_gate",
    round: 1,
    kind: "gate",
    status: "done",
    outcome: "approved",
    assignee_id: null,
    closed_at: "2026-12-07T01:00:00Z",
    ...overrides,
  };
}

function flowWith(tasks: IssueFlowTask[], managed = true) {
  return { managed, tasks } as unknown as IssueFlowState;
}

function childIssue(id: string, title: string) {
  return { id, title } as unknown as Issue;
}

function renderChecks() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = renderWithI18n(
    <QueryClientProvider client={qc}>
      <GateChecks wsId="ws-1" issueId="iss-1" />
    </QueryClientProvider>,
  );
  return { ...view, qc };
}

async function settle(qc: QueryClient) {
  await waitFor(() => expect(qc.isFetching()).toBe(0));
}

describe("GateChecks", () => {
  beforeEach(() => {
    mocks.getIssueFlow.mockReset();
    mocks.listChildIssues.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it("shows how many checks passed and one plain row per check", async () => {
    mocks.getIssueFlow.mockResolvedValue(
      flowWith([
        gateTask({ task: "voucher_gate", issue_id: "sub-1" }),
        gateTask({ task: "tax_gate", issue_id: "sub-2" }),
        gateTask({ task: "numbers_gate", issue_id: "sub-3" }),
      ]),
    );
    mocks.listChildIssues.mockResolvedValue({
      issues: [
        childIssue("sub-1", "Check the vouchers"),
        childIssue("sub-2", "Check the tax"),
        childIssue("sub-3", "Check the totals"),
      ],
    });

    const { qc } = renderChecks();

    expect(await screen.findByText("Reviewed 3/3")).toBeInTheDocument();
    expect(screen.getByText("Check the vouchers")).toBeInTheDocument();
    expect(screen.getByText("Check the tax")).toBeInTheDocument();
    expect(screen.getByText("Check the totals")).toBeInTheDocument();
    await settle(qc);
  });

  it("counts the latest round and shows the states in plain words", async () => {
    mocks.getIssueFlow.mockResolvedValue(
      flowWith([
        gateTask({ round: 1, outcome: "rejected", issue_id: "sub-1" }),
        gateTask({ round: 2, outcome: "approved", issue_id: "sub-1" }),
        gateTask({ task: "tax_gate", outcome: "blocked", issue_id: "sub-2" }),
      ]),
    );
    mocks.listChildIssues.mockResolvedValue({
      issues: [childIssue("sub-1", "Check the vouchers"), childIssue("sub-2", "Check the tax")],
    });

    const { qc } = renderChecks();

    expect(await screen.findByText("Reviewed 1/2")).toBeInTheDocument();
    expect(screen.getByText("Missing information")).toBeInTheDocument();
    expect(screen.queryByText("Not passed, being fixed")).not.toBeInTheDocument();
    await settle(qc);
  });

  it("never shows internal words or the issue identifier", async () => {
    mocks.getIssueFlow.mockResolvedValue(flowWith([gateTask({ outcome: "approved" })]));
    mocks.listChildIssues.mockResolvedValue({
      issues: [childIssue("sub-1", "Check the vouchers")],
    });

    const { container, qc } = renderChecks();
    await screen.findByText("Reviewed 1/1");

    const text = (container.textContent ?? "").toLowerCase();
    expect(text).not.toContain("gate");
    expect(text).not.toContain("flow");
    expect(text).not.toContain("agent");
    expect(text).not.toContain("mul-42");
    await settle(qc);
  });

  it("renders nothing when the request is not managed by a flow", async () => {
    mocks.getIssueFlow.mockResolvedValue(
      flowWith([gateTask({ outcome: "approved" })], false),
    );
    mocks.listChildIssues.mockResolvedValue({
      issues: [childIssue("sub-1", "Check the vouchers")],
    });

    const { container, qc } = renderChecks();
    await settle(qc);

    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing when the flow cannot be read", async () => {
    mocks.getIssueFlow.mockRejectedValue(new Error("boom"));
    mocks.listChildIssues.mockResolvedValue({ issues: [] });

    const { container, qc } = renderChecks();
    await settle(qc);

    expect(container).toBeEmptyDOMElement();
  });
});
