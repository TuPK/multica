// @vitest-environment jsdom

import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nProvider } from "@delegora/core/i18n/react";
import { catalogText } from "@delegora/core/catalog";
import type { Agent } from "@delegora/core/types";
import type { QuickstartOutcome, QuickstartSetOutcome, SquadTemplateId } from "@delegora/core/squads";
import enCommon from "../locales/en/common.json";
import enModals from "../locales/en/modals.json";
import enAgents from "../locales/en/agents.json";

const TEST_RESOURCES = {
  en: { common: enCommon, modals: enModals, agents: enAgents },
};

const mocks = vi.hoisted(() => ({
  agents: [] as Agent[],
  mutateAsync: vi.fn(),
  isPending: false,
  navigationPush: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
  onboardingQuestionnaire: undefined as Record<string, unknown> | undefined,
}));

vi.mock("@tanstack/react-query", () => ({
  useQuery: (opts: { queryKey?: unknown[] }) => {
    const key = opts.queryKey ?? [];
    if (key.includes("agents")) return { data: mocks.agents };
    if (key.includes("runtimes")) {
      return {
        data: [{ id: "rt-1", owner_id: "user-me", status: "online", visibility: "private" }],
        isLoading: false,
      };
    }
    return { data: [] };
  },
}));

vi.mock("@delegora/core/workspace/queries", () => ({
  agentListOptions: () => ({ queryKey: ["agents"] }),
  memberListOptions: () => ({ queryKey: ["members"] }),
}));

vi.mock("@delegora/core/runtimes", () => ({
  runtimeListOptions: () => ({ queryKey: ["runtimes"] }),
  isRuntimeUsableForUser: () => true,
}));

vi.mock("@delegora/core/squads", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/squads")>(
    "@delegora/core/squads",
  );
  return {
    ...actual,
    // The modal runs a squad set. These tests script one squad's outcome; it is wrapped as a set here.
    useSquadSetQuickstart: () => ({
      mutateAsync: async (args: { template: { id: SquadTemplateId; name: string } } & Record<string, unknown>) => {
        const scripted = (await mocks.mutateAsync(args)) as QuickstartOutcome | QuickstartSetOutcome;
        if ("items" in scripted) return scripted;
        return { items: [{ templateId: args.template.id, name: args.template.name, outcome: scripted }] } as QuickstartSetOutcome;
      },
      get isPending() {
        return mocks.isPending;
      },
    }),
  };
});

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (
    selector: (s: {
      user: { id: string; onboarding_questionnaire?: Record<string, unknown> } | null;
    }) => unknown,
  ) =>
    selector({
      user: { id: "user-me", onboarding_questionnaire: mocks.onboardingQuestionnaire },
    }),
}));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/paths", () => ({
  useWorkspacePaths: () => ({ squadDetail: (id: string) => `/ws/squads/${id}` }),
}));
vi.mock("../navigation", () => ({ useNavigation: () => ({ push: mocks.navigationPush }) }));
vi.mock("sonner", () => ({
  toast: { success: mocks.toastSuccess, error: mocks.toastError },
}));
vi.mock("../agents/components/runtime-picker", () => ({
  RuntimePicker: ({ onSelect }: { onSelect: (id: string) => void }) => (
    <button type="button" onClick={() => onSelect("rt-1")}>
      pick runtime
    </button>
  ),
}));

import { SquadQuickstartModal } from "./squad-quickstart";
import { SQUAD_TEMPLATES } from "@delegora/core/squads";

// The catalog name of a squad, as the modal shows it.
function squadNameOf(id: string): string {
  return SQUAD_TEMPLATES.find((t) => t.id === id)!.name;
}

function squadTitleRegex(id: SquadTemplateId): RegExp {
  const title = catalogText("squad", id, "en").title;
  return new RegExp(title.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
}

function renderModal() {
  const onClose = vi.fn();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <I18nProvider locale="en" resources={TEST_RESOURCES}>
      {children}
    </I18nProvider>
  );
  render(<SquadQuickstartModal onClose={onClose} />, { wrapper });
  return { onClose };
}

const readyOutcome: QuickstartOutcome = {
  agents: [{ role: "lead", name: "SDLC Lead", id: "a1", status: "created" }],
  squad: { id: "squad-9", status: "created" },
  workflow: { status: "created" },
  skills: { status: "skipped" },
  routines: [],
  sources: { status: "skipped", written: 0, failed: 0 },
};

describe("SquadQuickstartModal, squad sets", () => {
  beforeEach(() => {
    mocks.agents = [];
    mocks.isPending = false;
    mocks.onboardingQuestionnaire = undefined;
    mocks.mutateAsync.mockReset();
  });
  afterEach(cleanup);

  it("shows the squads a set installs, each checked, and none for a squad with no set", async () => {
    renderModal();
    const user = userEvent.setup();
    expect(screen.queryByText("Also installed with it")).not.toBeInTheDocument();

    await user.click(screen.getByRole("radio", { name: /one marketing squad/ }));

    expect(screen.getByText("Also installed with it")).toBeInTheDocument();
    for (const name of [/Marketing Studio/, /Content Studio/, /Growth Lab/, /PR & Comms/]) {
      expect(screen.getByRole("checkbox", { name })).toBeChecked();
    }
  });

  it("drops the agents of an unchecked squad from the list", async () => {
    renderModal();
    const user = userEvent.setup();
    await user.click(screen.getByRole("radio", { name: /one marketing squad/ }));
    expect(screen.getByText("Growth Lab Lead")).toBeInTheDocument();

    await user.click(screen.getByRole("checkbox", { name: /Growth Lab/ }));

    expect(screen.queryByText("Growth Lab Lead")).not.toBeInTheDocument();
  });

  it("shows the result of each squad under its own name", async () => {
    const ready = {
      agents: [],
      squad: { id: "squad-x", status: "created" },
      workflow: { status: "skipped" },
      skills: { status: "skipped" },
      routines: [],
      sources: { status: "skipped", written: 0, failed: 0 },
    } as QuickstartOutcome;
    const marketing = squadNameOf("marketing");
    const growth = squadNameOf("growth_lab");
    mocks.mutateAsync.mockResolvedValueOnce({
      items: [
        { templateId: "growth_lab", name: growth, outcome: ready },
        { templateId: "marketing", name: marketing, outcome: ready },
      ],
    });
    renderModal();
    const user = userEvent.setup();
    await user.click(screen.getByRole("radio", { name: /one marketing squad/ }));
    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));

    await waitFor(() => expect(screen.getByRole("heading", { name: growth })).toBeInTheDocument());
    expect(screen.getByRole("heading", { name: marketing })).toBeInTheDocument();
  });
});

describe("SquadQuickstartModal", () => {
  beforeEach(() => {
    mocks.agents = [];
    mocks.isPending = false;
    mocks.onboardingQuestionnaire = undefined;
    mocks.mutateAsync.mockReset();
  });
  afterEach(cleanup);

  it("lists both templates and the agents the first one needs", () => {
    renderModal();

    expect(screen.getByRole("radio", { name: /SDLC · New product/ })).toBeChecked();
    expect(screen.getByRole("radio", { name: /SDLC · Existing product/ })).not.toBeChecked();
    expect(screen.getByText("SDLC Lead")).toBeInTheDocument();
    expect(screen.getAllByText("New").length).toBeGreaterThan(0);
  });

  it("needs a runtime before it can create agents", async () => {
    renderModal();
    const user = userEvent.setup();

    expect(screen.getByRole("button", { name: "Create squad" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "pick runtime" }));

    expect(screen.getByRole("button", { name: "Create squad" })).toBeEnabled();
  });

  it("creates the greenfield squad with its workflow on the chosen runtime", async () => {
    mocks.mutateAsync.mockResolvedValue(readyOutcome);
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));

    const arg = mocks.mutateAsync.mock.calls[0]![0];
    expect(arg.template.id).toBe("sdlc_greenfield");
    expect(arg.options).toEqual({ runtimeId: "rt-1", createWorkflow: true });
    expect(await screen.findByText("Squad ready")).toBeInTheDocument();
    expect(mocks.toastSuccess).toHaveBeenCalled();
  });

  it("leaves the workflow out when its box is unticked", async () => {
    mocks.mutateAsync.mockResolvedValue(readyOutcome);
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("checkbox", { name: /SDLC Auto/ }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));

    expect(mocks.mutateAsync.mock.calls[0]![0].options.createWorkflow).toBe(false);
  });

  it("offers no workflow for the maintenance squad", async () => {
    renderModal();

    await userEvent.setup().click(screen.getByRole("radio", { name: /SDLC · Existing product/ }));

    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  });

  it("asks for no runtime when every agent already exists", async () => {
    const { SQUAD_ROLES } = await import("@delegora/core/squads");
    mocks.agents = Object.values(SQUAD_ROLES).map(
      (r) => ({ id: r.key, name: r.name, archived_at: null }) as unknown as Agent,
    );
    renderModal();

    expect(screen.queryByRole("button", { name: "pick runtime" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create squad" })).toBeEnabled();
  });

  it("shows what failed and offers to try again", async () => {
    mocks.mutateAsync.mockResolvedValueOnce({
      agents: [
        { role: "lead", name: "SDLC Lead", id: "a1", status: "created" },
        { role: "ux", name: "SDLC UX Designer", id: null, status: "failed", error: "runtime offline" },
      ],
      squad: { id: "squad-9", status: "created" },
      workflow: { status: "skipped" },
      skills: { status: "skipped" },
      routines: [],
      sources: { status: "skipped", written: 0, failed: 0 },
    } satisfies QuickstartOutcome);
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));

    expect(await screen.findByText("Finished with problems")).toBeInTheDocument();
    expect(screen.getByText("Failed: runtime offline")).toBeInTheDocument();
    mocks.mutateAsync.mockResolvedValueOnce(readyOutcome);
    await user.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(mocks.mutateAsync).toHaveBeenCalledTimes(2));
  });

  it("shows a routine left active without its paused start as partly done, not ready", async () => {
    mocks.toastSuccess.mockClear();
    mocks.mutateAsync.mockResolvedValueOnce({
      ...readyOutcome,
      routines: [
        {
          title: "Weekly scan",
          status: "partial",
          error: "the schedule was added to an active autopilot that should start paused; pause it on the autopilot if it should wait",
        },
      ],
    } satisfies QuickstartOutcome);
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));

    expect(await screen.findByText("Finished with problems")).toBeInTheDocument();
    expect(screen.getByText(/^Partly done: the schedule was added/)).toBeInTheDocument();
    expect(screen.queryByText("Squad ready")).not.toBeInTheDocument();
    expect(mocks.toastSuccess).not.toHaveBeenCalled();
  });

  it("opens the new squad", async () => {
    mocks.mutateAsync.mockResolvedValue(readyOutcome);
    const { onClose } = renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));
    await user.click(await screen.findByRole("button", { name: "Open squad" }));

    expect(onClose).toHaveBeenCalled();
    expect(mocks.navigationPush).toHaveBeenCalledWith("/ws/squads/squad-9");
  });

  it("says when the QA step was left out", async () => {
    mocks.mutateAsync.mockResolvedValue({
      ...readyOutcome,
      workflow: { status: "created", note: "qa_step_left_out" },
    } satisfies QuickstartOutcome);
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "pick runtime" }));
    await user.click(screen.getByRole("button", { name: "Create squad" }));

    expect(await screen.findByText(/Created without a QA step/)).toBeInTheDocument();
  });

  it("groups the templates under Core, Kit Viet and Verticals", () => {
    renderModal();

    expect(
      screen.getByRole("radiogroup", { name: "Core" }),
    ).toContainElement(screen.getByRole("radio", { name: /SDLC · New product/ }));
    expect(
      screen.getByRole("radiogroup", { name: "Kit Viet" }),
    ).toContainElement(screen.getByRole("radio", { name: /Office Admin/ }));
    expect(
      screen.getByRole("radiogroup", { name: "Verticals" }),
    ).toContainElement(screen.getByRole("radio", { name: /Healthcare/ }));
  });

  it("marks only the squads that need expert review", () => {
    renderModal();

    expect(
      within(screen.getByRole("radio", { name: /Healthcare/ })).getByText("Expert review"),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole("radio", { name: /Office Admin/ })).queryByText("Expert review"),
    ).not.toBeInTheDocument();
  });

  it("holds Create until the expert review is acknowledged", async () => {
    mocks.mutateAsync.mockResolvedValue(readyOutcome);
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("radio", { name: /Healthcare/ }));
    await user.click(screen.getByRole("button", { name: "pick runtime" }));

    expect(
      screen.getByText("A qualified person must review this squad's output before it is used."),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create squad" })).toBeDisabled();

    await user.click(screen.getByRole("checkbox", { name: "I will arrange that review." }));
    expect(screen.getByRole("button", { name: "Create squad" })).toBeEnabled();

    await user.click(screen.getByRole("button", { name: "Create squad" }));
    expect(mocks.mutateAsync.mock.calls[0]![0].template.id).toBe("kv_health");
  });

  it("asks for no acknowledgement on a squad without expert review", async () => {
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("radio", { name: /Office Admin/ }));
    await user.click(screen.getByRole("button", { name: "pick runtime" }));

    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
    expect(screen.queryByText("A qualified person must review this squad's output before it is used.")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create squad" })).toBeEnabled();
  });

  it("clears the acknowledgement when another squad is chosen", async () => {
    renderModal();
    const user = userEvent.setup();

    await user.click(screen.getByRole("radio", { name: /Healthcare/ }));
    await user.click(screen.getByRole("checkbox", { name: "I will arrange that review." }));
    await user.click(screen.getByRole("radio", { name: /Office Admin/ }));
    await user.click(screen.getByRole("radio", { name: /Healthcare/ }));

    expect(screen.getByRole("checkbox", { name: "I will arrange that review." })).not.toBeChecked();
  });

  // The registry closes the modal by setting `open` to false. A dialog that
  // ignores it stays on screen with no way to dismiss it.
  it("closes when the registry sets open to false", async () => {
    const onClose = vi.fn();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <I18nProvider locale="en" resources={TEST_RESOURCES}>
        {children}
      </I18nProvider>
    );
    const { rerender } = render(<SquadQuickstartModal open onClose={onClose} />, { wrapper });
    expect(screen.getByRole("button", { name: "Cancel" })).toBeInTheDocument();

    rerender(<SquadQuickstartModal open={false} onClose={onClose} />);

    await waitFor(() => expect(screen.queryByRole("button", { name: "Cancel" })).not.toBeInTheDocument());
  });

  it("puts recommended squads in a leading group and selects the first one for a teacher", () => {
    mocks.onboardingQuestionnaire = { role: "teacher" };
    renderModal();

    const groups = screen.getAllByRole("radiogroup");
    expect(groups[0]).toHaveAccessibleName("Suggested for you");

    const educationRadios = screen.getAllByRole("radio", { name: squadTitleRegex("kv_education") });
    expect(educationRadios).toHaveLength(1);
    expect(educationRadios[0]).toHaveAttribute("aria-checked", "true");
    expect(groups[0]).toContainElement(educationRadios[0]!);
  });

  it("keeps the default grouping and selection for an engineer", () => {
    mocks.onboardingQuestionnaire = { role: "engineer" };
    renderModal();

    expect(screen.queryByRole("radiogroup", { name: "Suggested for you" })).not.toBeInTheDocument();
    expect(screen.getByRole("radio", { name: squadTitleRegex(SQUAD_TEMPLATES[0]!.id) })).toHaveAttribute(
      "aria-checked",
      "true",
    );
  });
});
