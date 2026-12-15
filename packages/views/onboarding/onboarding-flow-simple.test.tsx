import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { configStore } from "@delegora/core/config";
import { SIMPLE_MODE_FLAG } from "@delegora/core/feature-flags";
import { I18nProvider } from "@delegora/core/i18n/react";
import type { User } from "@delegora/core/types";
import enCommon from "../locales/en/common.json";
import enOnboarding from "../locales/en/onboarding.json";
import enWorkspace from "../locales/en/workspace.json";

const TEST_RESOURCES = {
  en: { common: enCommon, onboarding: enOnboarding, workspace: enWorkspace },
};

const mocks = vi.hoisted(() => ({
  updateMe: vi.fn(),
  ensureManagedMachine: vi.fn(),
  saveQuestionnaire: vi.fn(),
  completeOnboarding: vi.fn(),
  bootstrapMika: vi.fn(),
  createIssue: vi.fn(),
  createWorkspace: vi.fn(),
  setUser: vi.fn(),
  toastError: vi.fn(),
  user: {
    id: "u-1",
    email: "t@example.com",
    name: "Teacher",
    avatar_url: null,
    onboarding_questionnaire: {},
    ui_mode: "full",
  } as unknown as User,
}));

vi.mock("sonner", () => ({ toast: { error: mocks.toastError } }));

vi.mock("../auth", () => ({ useLogout: () => vi.fn() }));

vi.mock("@delegora/core/api", async () => {
  const actual = await vi.importActual<Record<string, unknown>>("@delegora/core/api");
  return {
    ...actual,
    api: {
      getBaseUrl: () => "https://delegora.io.vn",
      updateMe: (...args: unknown[]) => mocks.updateMe(...args),
      ensureManagedMachine: () => mocks.ensureManagedMachine(),
      createIssue: (...args: unknown[]) => mocks.createIssue(...args),
      createWorkspace: (...args: unknown[]) => mocks.createWorkspace(...args),
    },
  };
});

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector: (s: { user: User; setUser: typeof mocks.setUser }) => unknown) =>
      selector({ user: mocks.user, setUser: mocks.setUser }),
    { getState: () => ({ user: mocks.user, setUser: mocks.setUser }) },
  ),
}));

vi.mock("@delegora/core/workspace", () => ({
  useWorkspaceList: () => ({ workspaces: [], ready: true }),
}));

vi.mock("@delegora/core/onboarding", async () => {
  const actual = await vi.importActual<Record<string, unknown>>("@delegora/core/onboarding");
  return {
    ...actual,
    saveQuestionnaire: (...args: unknown[]) => mocks.saveQuestionnaire(...args),
    completeOnboarding: (...args: unknown[]) => mocks.completeOnboarding(...args),
    useBootstrapMika: () => ({ mutateAsync: mocks.bootstrapMika }),
  };
});

const NEW_WORKSPACE = { id: "ws-new", slug: "new-ws", name: "New" };

vi.mock("./steps/step-welcome", () => ({
  StepWelcome: ({ onNext }: { onNext: () => void }) => (
    <button type="button" onClick={onNext}>
      start welcome
    </button>
  ),
}));

vi.mock("./steps/step-workspace", () => ({
  StepWorkspace: ({ onCreated }: { onCreated: (ws: unknown) => void }) => (
    <button type="button" onClick={() => onCreated(NEW_WORKSPACE)}>
      create workspace
    </button>
  ),
}));

vi.mock("./steps/step-runtime-connect", () => ({
  StepRuntimeConnect: ({
    onNext,
  }: {
    onNext: (rt: { id: string } | null) => Promise<void>;
  }) => (
    <div>
      <button type="button" onClick={() => void onNext({ id: "rt-1" })}>
        connect runtime
      </button>
      <button type="button" onClick={() => void onNext(null)}>
        skip runtime
      </button>
    </div>
  ),
}));

import { OnboardingFlow } from "./onboarding-flow";

function renderFlow() {
  const onComplete = vi.fn();
  render(
    <I18nProvider locale="en" resources={TEST_RESOURCES}>
      <OnboardingFlow onComplete={onComplete} />
    </I18nProvider>,
  );
  return { onComplete };
}

beforeEach(() => {
  vi.clearAllMocks();
  configStore.getState().setFeatureFlags({});
  mocks.saveQuestionnaire.mockResolvedValue(undefined);
  mocks.completeOnboarding.mockResolvedValue(undefined);
  mocks.bootstrapMika.mockResolvedValue({ chatSession: { id: "chat-1" } });
  mocks.createIssue.mockResolvedValue({ id: "issue-1", identifier: "NEW-1" });
  mocks.createWorkspace.mockResolvedValue(NEW_WORKSPACE);
  mocks.updateMe.mockResolvedValue({ ...mocks.user, ui_mode: "simple" });
  mocks.ensureManagedMachine.mockResolvedValue({ status: "running", reason: "" });
});

describe("OnboardingFlow — simple_mode pilot professions", () => {
  it("skips workspace-name and machine-connection steps, sets ui_mode: simple, and finishes at home when simple_mode is on and role is teacher", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    const { onComplete } = renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: "Teacher" }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    await waitFor(() => {
      expect(mocks.createWorkspace).toHaveBeenCalledTimes(1);
      expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "simple" });
      expect(onComplete).toHaveBeenCalledWith(NEW_WORKSPACE, { kind: "home" });
    });
    expect(screen.queryByRole("button", { name: "create workspace" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "connect runtime" })).not.toBeInTheDocument();
  });

  it("skips workspace-name and machine-connection steps for real_estate when simple_mode is on", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    const { onComplete } = renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: "Real estate agent" }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    await waitFor(() => {
      expect(mocks.createWorkspace).toHaveBeenCalledTimes(1);
      expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "simple" });
      expect(onComplete).toHaveBeenCalledWith(NEW_WORKSPACE, { kind: "home" });
    });
  });

  it("keeps the connect step when the managed machine is not available", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    mocks.ensureManagedMachine.mockResolvedValue({ status: "unavailable", reason: "" });
    const { onComplete } = renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: "Teacher" }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect(await screen.findByRole("button", { name: "create workspace" })).toBeInTheDocument();
    expect(mocks.createWorkspace).not.toHaveBeenCalled();
    expect(onComplete).not.toHaveBeenCalled();
    expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "simple" });
  });

  it("takes the full interface when the person switches it, and does not skip steps", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: "Teacher" }));
    fireEvent.click(screen.getByRole("radio", { name: "Full" }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect(await screen.findByRole("button", { name: "create workspace" })).toBeInTheDocument();
    expect(mocks.ensureManagedMachine).not.toHaveBeenCalled();
    expect(mocks.createWorkspace).not.toHaveBeenCalled();
    expect(mocks.updateMe).not.toHaveBeenCalled();
  });

  it("skipping the whole step means the full interface and the normal steps", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: "Teacher" }));
    fireEvent.click(screen.getByRole("button", { name: "Skip" }));

    expect(await screen.findByRole("button", { name: "create workspace" })).toBeInTheDocument();
    expect(mocks.ensureManagedMachine).not.toHaveBeenCalled();
  });

  it("keeps existing chat destination for non-pilot roles when simple_mode is on", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    const { onComplete } = renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: /Engineer/i }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    fireEvent.click(screen.getByRole("button", { name: "create workspace" }));
    fireEvent.click(screen.getByRole("button", { name: "connect runtime" }));

    await waitFor(() => {
      expect(onComplete).toHaveBeenCalledWith(NEW_WORKSPACE, {
        kind: "chat",
        sessionId: "chat-1",
      });
    });
    expect(mocks.updateMe).not.toHaveBeenCalled();
  });

  it("keeps existing behavior for teacher when simple_mode flag is off", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: false });
    const { onComplete } = renderFlow();

    fireEvent.click(screen.getByRole("button", { name: "start welcome" }));
    fireEvent.click(screen.getByRole("radio", { name: "Teacher" }));
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    fireEvent.click(screen.getByRole("button", { name: "create workspace" }));
    fireEvent.click(screen.getByRole("button", { name: "connect runtime" }));

    await waitFor(() => {
      expect(onComplete).toHaveBeenCalledWith(NEW_WORKSPACE, {
        kind: "chat",
        sessionId: "chat-1",
      });
    });
    expect(mocks.updateMe).not.toHaveBeenCalled();
  });
});
