import { beforeEach, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { setApiInstance } from "@delegora/core/api";
import type { ApiClient } from "@delegora/core/api/client";
import { WorkspaceSlugProvider } from "@delegora/core/paths";
import { NavigationProvider } from "../navigation/context";
import type { NavigationAdapter } from "../navigation/types";
import { renderWithI18n } from "../test/i18n";
import { HandoverPage } from "./handover-page";

vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws" }));

function navigationAdapter(): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (path) => path,
  };
}

const sheet = {
  format: "delegora-handover/1",
  generated_at: "2026-12-08T00:00:00Z",
  state: "open",
  work: { issue_id: "i-1", identifier: "TST-1", title: "Sample request", project_id: null, project_title: null, done_at: null },
  performers: [],
  checks: [],
  rules: [],
  signoff: null,
  durable: null,
  truncated: false,
};

let api: { request: ReturnType<typeof vi.fn> };

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <NavigationProvider value={navigationAdapter()}>
    <WorkspaceSlugProvider slug="acme">
      <QueryClientProvider client={qc}>
        <HandoverPage issueRef="TST-1" />
      </QueryClientProvider>
    </WorkspaceSlugProvider>
    </NavigationProvider>,
  );
}

beforeEach(() => {
  api = { request: vi.fn().mockResolvedValue(sheet) };
  setApiInstance(api as unknown as ApiClient);
});

it("prints one column: the title, the request, a link back, and no navigation", async () => {
  renderPage();
  expect(await screen.findByRole("heading", { name: /Handover sheet · TST-1/ })).toBeInTheDocument();
  expect(screen.getByText("Sample request")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Back to the request" })).toHaveAttribute("href", "/acme/issues/TST-1");
  expect(screen.queryByRole("navigation")).toBeNull();
  // The controls are hidden in print.
  expect(screen.getByRole("button", { name: "Print" }).closest("header")).toHaveClass("print:hidden");
});

it("says so when the request has no sheet", async () => {
  api.request.mockRejectedValue(Object.assign(new Error("not found"), { status: 404 }));
  renderPage();
  expect(await screen.findByText("There is no handover sheet for this request.")).toBeInTheDocument();
});
