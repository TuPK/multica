import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { setApiInstance } from "@delegora/core/api";
import type { ApiClient } from "@delegora/core/api/client";
import type { ProjectWatch, ProjectWatchFinding } from "@delegora/core/projects/watch";
import { renderWithI18n } from "../../test/i18n";
import { ProjectWatchStatus } from "./project-watch-status";

vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "workspace-1" }));
vi.mock("@delegora/core/paths", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useWorkspacePaths: () => ({ issueDetail: (ref: string) => `/acme/issues/${ref}` }),
}));
vi.mock("../../navigation", () => ({
  AppLink: ({ href, children, ...rest }: { href: string; children: React.ReactNode }) => <a href={href} {...rest}>{children}</a>,
}));

const getProjectWatch = vi.fn();
const rerunIssue = vi.fn();

const finding = (over: Partial<ProjectWatchFinding>): ProjectWatchFinding => ({
  id: over.kind ?? "f", issue_id: "issue-1", identifier: "ABC-1", title: "Build it", kind: "run_ended_open", group: "stalled",
  since: new Date().toISOString(), behind: 0, heal_count: 0, lead_wakes: 0, next_step: "lead", ...over,
});

function show(watch: Partial<ProjectWatch>) {
  getProjectWatch.mockResolvedValue({
    enabled: true, acting: false, state: "healthy", evaluated_at: new Date().toISOString(), monitoring_stopped: false, findings: [], ...watch,
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(<QueryClientProvider client={client}><ProjectWatchStatus projectId="project-1" /></QueryClientProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  setApiInstance({ getProjectWatch, rerunIssue } as unknown as ApiClient);
});

describe("ProjectWatchStatus", () => {
  it("shows nothing while the watch is off", async () => {
    const { container } = show({ enabled: false });
    await waitFor(() => expect(getProjectWatch).toHaveBeenCalledWith("project-1"));
    expect(container).toBeEmptyDOMElement();
  });

  it("shows one line for a project that moves", async () => {
    show({});
    expect(await screen.findByText("Work is moving")).toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });

  it("lists why each issue stands still, with a way to close the list", async () => {
    show({ state: "stalled", findings: [finding({ behind: 3 }), finding({ kind: "made_up_later", identifier: "ABC-2", next_step: "person" })] });
    const toggle = await screen.findByRole("button", { name: /Stalled/ });
    expect(screen.getByText("2")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /ABC-1/ })).toHaveAttribute("href", "/acme/issues/ABC-1");
    expect(screen.getByText(/The last run ended but the issue is still open/)).toBeInTheDocument();
    expect(screen.getByText(/Holding up: 3/)).toBeInTheDocument();
    expect(screen.getByText(/Unknown cause/)).toBeInTheDocument();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "false");
  });

  it("reruns a failed run and starts a run that waits for hours", async () => {
    rerunIssue.mockResolvedValue({});
    show({ state: "stalled", findings: [
      finding({ kind: "run_failed", issue_id: "failed" }), finding({ kind: "long_deferral", issue_id: "later" }), finding({ kind: "no_runner", issue_id: "none" }),
    ] });
    await userEvent.click(await screen.findByRole("button", { name: "Retry run" }));
    await userEvent.click(screen.getByRole("button", { name: "Run now" }));
    expect(rerunIssue.mock.calls.map(([id]) => id)).toEqual(["failed", "later"]);
    await waitFor(() => expect(getProjectWatch.mock.calls.length).toBeGreaterThan(1));
  });

  it("says when nothing watches the project", async () => {
    show({ monitoring_stopped: true });
    expect(await screen.findByText("Monitoring has stopped")).toBeInTheDocument();
    expect(screen.queryByText("Work is moving")).not.toBeInTheDocument();
  });
});
