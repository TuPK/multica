/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { chatKeys } from "@delegora/core/chat/queries";
import { companySetupKeys, type CompanySetupReadiness } from "@delegora/core/company";
import { workspaceKeys } from "@delegora/core/workspace/queries";
import type { Agent, Squad } from "@delegora/core/types";
import { renderWithI18n } from "../../test/i18n";
import { CompanySetupCard } from "./company-setup-card";

const admin = vi.hoisted(() => ({ value: true }));
const api = vi.hoisted(() => ({
  getCompanySetup: vi.fn(),
  setupCompany: vi.fn(),
  pinChatAgent: vi.fn(),
  listChatPinnedAgents: vi.fn(),
  listAgents: vi.fn(),
  listSquads: vi.fn(),
  listAutopilots: vi.fn(),
  listCompanyFloors: vi.fn(),
}));

vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));

vi.mock("../lib/use-company-admin", () => ({ useCompanyAdmin: () => admin.value }));

vi.mock("@delegora/core/paths", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/paths")>()),
  useWorkspacePaths: () => ({ agentDetail: (id: string) => `/acme/agents/${id}` }),
}));

vi.mock("../../navigation", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../navigation")>()),
  AppLink: ({ children, ...props }: React.ComponentProps<"a">) => <a {...props}>{children}</a>,
}));

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api,
}));

const NOT_SET_UP: CompanySetupReadiness = {
  runtime_online: true,
  secretary_id: null,
  secretary_desk_project_id: null,
  secretary_runtime_bound: false,
  executive_floor: false,
  autopilot_daily: false,
  autopilot_weekly_paused: false,
  secretary_instructions_current: true,
  ready: false,
};

const READY: CompanySetupReadiness = {
  runtime_online: true,
  secretary_id: "sec-1",
  secretary_desk_project_id: "desk-1",
  secretary_runtime_bound: true,
  executive_floor: true,
  autopilot_daily: true,
  autopilot_weekly_paused: true,
  secretary_instructions_current: true,
  ready: true,
};

const AGENTS = [{ id: "sec-1", name: "Secretary", runtime_id: "rt-1", archived_at: null }] as Agent[];

describe("CompanySetupCard", () => {
  let queryClient: QueryClient;
  let pinned: { agent_id: string; position: number }[];

  beforeEach(() => {
    vi.clearAllMocks();
    admin.value = true;
    pinned = [];
    api.listChatPinnedAgents.mockImplementation(async () => pinned);
    api.pinChatAgent.mockImplementation(async (agentId: string) => {
      pinned = [...pinned, { agent_id: agentId, position: pinned.length + 1 }];
      return pinned.at(-1);
    });
    api.listAgents.mockResolvedValue(AGENTS);
    api.listSquads.mockResolvedValue([]);
    api.listAutopilots.mockResolvedValue({ autopilots: [], total: 0 });
    api.listCompanyFloors.mockResolvedValue([]);
    queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    queryClient.setQueryData(workspaceKeys.agents("ws-1"), AGENTS);
    queryClient.setQueryData(workspaceKeys.squads("ws-1"), [] as Squad[]);
    queryClient.setQueryData(chatKeys.pinnedAgents("ws-1"), pinned);
  });
  afterEach(cleanup);

  function setup(readiness: CompanySetupReadiness, { open = true }: { open?: boolean } = {}) {
    api.getCompanySetup.mockResolvedValue(readiness);
    queryClient.setQueryData(companySetupKeys.all("ws-1"), readiness);
    renderWithI18n(
      <QueryClientProvider client={queryClient}>
        <CompanySetupCard />
      </QueryClientProvider>,
    );
    // The checklist lives behind the header trigger; open it for the content assertions.
    const trigger = screen.queryByRole("button", { name: /Company setup|Next step/ });
    if (trigger && open) fireEvent.click(trigger);
  }

  it("keeps the checklist out of the page until the trigger opens it", () => {
    setup(NOT_SET_UP, { open: false });
    expect(screen.queryByText("Agent runtime online")).toBeNull();
    expect(screen.getByRole("button", { name: /Company setup/ }).textContent).toContain("1/6");
  });

  it("shows the install guide and a retry when the agent runtime is missing", () => {
    setup({ ...NOT_SET_UP, runtime_online: false });
    expect(screen.getByText("Install an agent runtime on the machine that runs the Delegora daemon, then retry.")).toBeTruthy();
    const guide = screen.getByRole("link", { name: /Install guide/ });
    expect(guide.getAttribute("href")).toMatch(/\/install-agent-runtime$/);
    expect(guide.getAttribute("target")).toBe("_blank");
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Set up" })).toBeNull();
  });

  it("lists the readiness checklist with the missing pieces marked", () => {
    setup(NOT_SET_UP);
    expect(screen.getByText("Agent runtime online")).toBeTruthy();
    expect(screen.getByText("Executive floor").className).toContain("text-muted-foreground");
    expect(screen.getByRole("button", { name: "Set up" })).toBeTruthy();
  });

  it("offers the Market Research squad once the company is set up", () => {
    setup(READY);
    expect(screen.getByRole("button", { name: "Create the Market Research squad" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Set up" })).toBeNull();
  });

  it("hides the card for a member once the company is set up", () => {
    admin.value = false;
    setup(READY);
    expect(screen.queryByText("Set up your company")).toBeNull();
  });

  it("gives a member read-only status with no action", () => {
    admin.value = false;
    setup(NOT_SET_UP);
    expect(screen.getByText("An owner or admin finishes setup")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Set up" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  it("sets up the company and pins the Secretary once", async () => {
    api.setupCompany.mockResolvedValue(READY);
    setup(NOT_SET_UP);
    // The refetch that follows setup sees the finished company.
    api.getCompanySetup.mockResolvedValue(READY);
    fireEvent.click(screen.getByRole("button", { name: "Set up" }));
    await waitFor(() => expect(api.setupCompany).toHaveBeenCalledTimes(1));
    expect(api.setupCompany.mock.calls[0]?.[0]).toEqual(
      expect.objectContaining({ secretary_instructions: expect.any(String) }),
    );
    await waitFor(() => expect(api.pinChatAgent).toHaveBeenCalledTimes(1));
    expect(api.pinChatAgent).toHaveBeenCalledWith("sec-1");
  });

  it("offers to update outdated Secretary instructions and sends the update only on that choice", async () => {
    api.setupCompany.mockResolvedValue({ ...READY, secretary_instructions_current: true });
    setup({ ...READY, secretary_instructions_current: false });
    fireEvent.click(screen.getByRole("button", { name: "Update instructions" }));
    await waitFor(() => expect(api.setupCompany).toHaveBeenCalledTimes(1));
    expect(api.setupCompany.mock.calls[0]?.[0]).toEqual(
      expect.objectContaining({ update_secretary_instructions: true }),
    );
  });

  it("does not offer the instruction update while the Secretary runs the starter instructions", () => {
    setup(READY);
    expect(screen.queryByRole("button", { name: "Update instructions" })).toBeNull();
  });

  it("shows the runtime step, not the install guide, when the Secretary waits for a runtime", () => {
    setup({ ...NOT_SET_UP, secretary_id: "sec-1", secretary_runtime_bound: false });
    expect(screen.getByText("Choose a runtime for the Secretary")).toBeTruthy();
    const link = screen.getByRole("link", { name: "Open Secretary settings" });
    expect(link.getAttribute("href")).toBe("/acme/agents/sec-1");
    expect(screen.queryByRole("link", { name: /Install guide/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Set up" })).toBeNull();
  });

  it("drops the runtime step once the Secretary has a runtime", () => {
    setup(READY);
    expect(screen.queryByText("Choose a runtime for the Secretary")).toBeNull();
    expect(screen.getByText("Secretary runtime")).toBeTruthy();
  });

  it("shows the install guide, not the runtime step, when no runtime is online anywhere", () => {
    setup({ ...NOT_SET_UP, runtime_online: false, secretary_id: "sec-1", secretary_runtime_bound: false });
    expect(screen.getByRole("link", { name: /Install guide/ })).toBeTruthy();
    expect(screen.queryByText("Choose a runtime for the Secretary")).toBeNull();
  });
});
