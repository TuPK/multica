// @vitest-environment jsdom

import { cleanup, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Proposal } from "@delegora/core/company";
import { renderWithI18n } from "../../test/i18n";
import { IssueDecisionBanner } from "./issue-decision-banner";

const listProposals = vi.fn<(params: { state?: string }) => Promise<Proposal[]>>();

vi.mock("@delegora/core/api", () => ({
  api: {
    listProposals: (params: { state?: string }) => listProposals(params),
  },
}));
vi.mock("@delegora/core/hooks", () => ({
  useWorkspaceId: () => "workspace-1",
}));
vi.mock("@delegora/core/permissions", () => ({
  useIsGuest: () => false,
}));
vi.mock("@delegora/core/paths", () => ({
  useWorkspacePaths: () => ({ company: () => "/acme/company" }),
}));
vi.mock("../../navigation", () => ({
  AppLink: ({ href, children, className }: { href: string; children: ReactNode; className?: string }) => (
    <a href={href} className={className}>
      {children}
    </a>
  ),
}));

function proposal(overrides: Partial<Proposal>): Proposal {
  return { id: "proposal-1", title: "Release to production", cited_issue_ids: [], state: "pending", ...overrides } as Proposal;
}

function renderBanner(issueId: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <IssueDecisionBanner issueId={issueId} />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  listProposals.mockReset();
});

describe("IssueDecisionBanner", () => {
  it("links a pending proposal that cites this request to its decision in the company queue", async () => {
    listProposals.mockResolvedValue([
      proposal({ id: "other", title: "Unrelated", cited_issue_ids: ["other-issue"] }),
      proposal({ id: "release", title: "Release to production", cited_issue_ids: ["request-1"] }),
    ]);
    renderBanner("request-1");

    const link = await screen.findByRole("link", { name: /Release to production/ });
    expect(link.getAttribute("href")).toBe("/acme/company?decision=release");
    expect(listProposals).toHaveBeenCalledWith({ state: "pending" });
  });

  it("renders nothing when no pending proposal cites this request", async () => {
    listProposals.mockResolvedValue([proposal({ cited_issue_ids: ["other-issue"] })]);
    const { container } = renderBanner("request-1");

    await vi.waitFor(() => expect(listProposals).toHaveBeenCalled());
    expect(container.querySelector("a")).toBeNull();
  });
});
