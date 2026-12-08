import { beforeEach, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ApiError, setApiInstance } from "@delegora/core/api";
import type { ApiClient } from "@delegora/core/api/client";
import { WorkspaceSlugProvider } from "@delegora/core/paths";
import { NavigationProvider } from "../navigation/context";
import type { NavigationAdapter } from "../navigation/types";
import { renderWithI18n } from "../test/i18n";
import { HandoverPanel } from "./handover-panel";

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
  state: "completed",
  work: { issue_id: "i-1", identifier: "TST-1", title: "Sample", project_id: null, project_title: null, done_at: null },
  performers: [{ type: "agent", id: "a-1", name: "Drafter", provider: "", model: "", step: "draft" }],
  checks: [{ step: "review", task: "check", title: "Numbers gate", result: "pass", checker_name: "Checker", closed_at: null }],
  rules: [
    { regulation: "tst_register", code: "TST-012", cited_version: "1.0.0", status: "changed", text: "Rate twelve." },
    { regulation: "tst_register", code: "TST-001", cited_version: "1.0.0", status: "current", text: "Limit one." },
  ],
  signoff: { name: "Owner", credential_kind: "tax_agent", signed_at: "2026-12-08T01:00:00Z" },
  durable: null,
  truncated: false,
};

let api: { request: ReturnType<typeof vi.fn> };
let qc: QueryClient;

function renderPanel() {
  return renderWithI18n(
    <NavigationProvider value={navigationAdapter()}>
    <WorkspaceSlugProvider slug="acme">
      <QueryClientProvider client={qc}>
        <HandoverPanel wsId="ws" issueId="TST-1" />
      </QueryClientProvider>
    </WorkspaceSlugProvider>
    </NavigationProvider>,
  );
}

beforeEach(() => {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  api = { request: vi.fn().mockResolvedValue(sheet) };
  setApiInstance(api as unknown as ApiClient);
});

it("renders nothing when the request has no sheet", async () => {
  api.request.mockRejectedValue(new ApiError("not found", 404, "Not Found", { code: "handover_not_found" }));
  const { container } = renderPanel();
  await vi.waitFor(() => expect(api.request).toHaveBeenCalled());
  expect(screen.queryByText("Handover sheet")).toBeNull();
  expect(container.querySelector("section")).toBeNull();
});

it("shows the checks, the people, the signer and the link to the printable sheet", async () => {
  renderPanel();
  expect(await screen.findByText("Numbers gate")).toBeInTheDocument();
  expect(screen.getByText("Passed")).toBeInTheDocument();
  expect(screen.getByText("Checked by Checker")).toBeInTheDocument();
  expect(screen.getByText("Drafter")).toBeInTheDocument();
  expect(screen.getByText("Completed and signed off by Owner")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Open the handover sheet" })).toHaveAttribute("href", "/acme/issues/TST-1/handover");
});

it("says in plain words when a cited rule has changed since it was cited", async () => {
  renderPanel();
  expect(await screen.findByText("TST-012@1.0.0")).toBeInTheDocument();
  expect(screen.getByText(/Changed since it was cited/)).toBeInTheDocument();
  // A current rule carries no warning sentence.
  expect(screen.getAllByText("Current")).toHaveLength(1);
});
