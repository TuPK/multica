import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { ApiError, PlanLimitReachedError } from "@delegora/core/api";
import { I18nProvider } from "@delegora/core/i18n/react";
import enCommon from "../../locales/en/common.json";
import enOnboarding from "../../locales/en/onboarding.json";
import enWorkspace from "../../locales/en/workspace.json";
import type { Workspace } from "@delegora/core/types";

const TEST_RESOURCES = {
  en: {
    common: enCommon,
    onboarding: enOnboarding,
    workspace: enWorkspace,
  },
};

type MockConfigState = {
  workspaceCreationDisabled: boolean;
  daemonAppUrl: string;
};

const mockLogout = vi.hoisted(() => vi.fn());
const mockUseConfigStore = vi.hoisted(() =>
  vi.fn((selector: (state: MockConfigState) => unknown) =>
    selector({ workspaceCreationDisabled: false, daemonAppUrl: "" }),
  ),
);

const authUser = vi.hoisted(() => ({ name: "" as string | undefined }));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (selector: (s: { user: { name?: string } | null }) => unknown) =>
    selector({ user: authUser.name === undefined ? null : { name: authUser.name } }),
}));

vi.mock("../../auth", () => ({
  useLogout: () => mockLogout,
}));

vi.mock("@delegora/core/config", () => ({
  useConfigStore: (selector: (state: MockConfigState) => unknown) =>
    mockUseConfigStore(selector),
}));

const mockCreateMutate = vi.hoisted(() => vi.fn());
const mockToastError = vi.hoisted(() => vi.fn());

vi.mock("sonner", () => ({
  toast: { error: mockToastError },
}));

vi.mock("@delegora/core/workspace/mutations", () => ({
  useCreateWorkspace: () => ({ mutate: mockCreateMutate, isPending: false }),
}));

vi.mock("@delegora/core/api", async () => {
  const actual = await vi.importActual<Record<string, unknown>>(
    "@delegora/core/api",
  );
  return {
    ...actual,
    api: { getBaseUrl: () => "http://127.0.0.1:8080" },
  };
});

beforeEach(() => {
  mockCreateMutate.mockReset();
  mockToastError.mockReset();
});

import { StepWorkspace } from "./step-workspace";

function I18nWrapper({ children }: { children: ReactNode }) {
  return (
    <I18nProvider locale="en" resources={TEST_RESOURCES}>
      {children}
    </I18nProvider>
  );
}

function renderStep({
  existing,
  disabled,
  daemonAppUrl = "",
}: {
  existing: Workspace | null;
  disabled: boolean;
  daemonAppUrl?: string;
}) {
  mockUseConfigStore.mockImplementation(
    (selector: (state: MockConfigState) => unknown) =>
      selector({ workspaceCreationDisabled: disabled, daemonAppUrl }),
  );
  return render(
    <StepWorkspace existing={existing} onCreated={vi.fn()} />,
    { wrapper: I18nWrapper },
  );
}

const EXISTING_WORKSPACE: Workspace = {
  id: "00000000-0000-0000-0000-000000000001",
  name: "Acme",
  slug: "acme",
  description: null,
  context: null,
  settings: {},
  repos: [],
  issue_prefix: "ACM",
  created_at: "2025-01-01T00:00:00Z",
  updated_at: "2025-01-01T00:00:00Z",
} as unknown as Workspace;

// Regression for #3433 (PR feedback): when DISABLE_WORKSPACE_CREATION is on,
// every onboarding entry point must steer the user toward an existing
// workspace or a logout escape — never toward the create form, even
// indirectly (stale CTA copy, "or start another" prose, etc.).
describe("StepWorkspace — DISABLE_WORKSPACE_CREATION gate", () => {
  it("renders the create form when the flag is off and the user has no workspace", () => {
    renderStep({ existing: null, disabled: false });

    expect(
      screen.getByText("Name your workspace.", { exact: false }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Workspace name")).toBeInTheDocument();
    expect(screen.getByLabelText("URL")).toBeInTheDocument();
  });

  it("hides the create form and shows the disabled notice when the flag is on and there is no workspace", () => {
    renderStep({ existing: null, disabled: true });

    expect(
      screen.getByText("Ask your administrator for an invitation.", {
        exact: false,
      }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Workspace name")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("URL")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /sign out/i })).toBeInTheDocument();
  });

  it("forces the existing-workspace-only state when the flag is on and the user already has a workspace", () => {
    renderStep({ existing: EXISTING_WORKSPACE, disabled: true });

    // Disabled-specific copy is used in place of the "or start another" prose.
    expect(
      screen.getByText("Continue with Acme.", { exact: false }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/start another/i),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText(/create a new one alongside it/i),
    ).not.toBeInTheDocument();

    // Resume picker still shows the existing workspace card (its name
    // appears in both the avatar and the card label — at least one is
    // enough to know the card is rendered), but the "Create a new
    // workspace" radio card is gone entirely.
    expect(screen.getAllByText("Acme").length).toBeGreaterThan(0);
    expect(
      screen.queryByText("Create a new workspace", { exact: false }),
    ).not.toBeInTheDocument();

    // CTA is pre-selected to the existing-only action and immediately
    // enabled, so the user can press it without further interaction.
    const cta = screen.getByRole("button", { name: "Open Acme" });
    expect(cta).toBeEnabled();
  });
});

// #4263: the workspace URL prefix must reflect the deployment's own host on
// self-hosted instances instead of the hardcoded `app.delegora.io.vn`.
describe("StepWorkspace — workspace URL prefix", () => {
  it("shows the brand host when no app URL is configured", () => {
    renderStep({ existing: null, disabled: false });
    expect(screen.getByText("app.delegora.io.vn/")).toBeInTheDocument();
  });

  it("shows the deployment host for self-hosted instances", () => {
    renderStep({
      existing: null,
      disabled: false,
      daemonAppUrl: "https://delegora.example.com",
    });
    expect(screen.getByText("delegora.example.com/")).toBeInTheDocument();
    expect(screen.queryByText("app.delegora.io.vn/")).not.toBeInTheDocument();
  });
});

describe("StepWorkspace — random workspace identity", () => {
  it("fills the name and a suffixed URL from the celestial list", () => {
    renderStep({ existing: null, disabled: false });

    fireEvent.click(screen.getByRole("button", { name: "Random" }));

    const name = screen.getByLabelText("Workspace name") as HTMLInputElement;
    const slug = screen.getByLabelText("URL") as HTMLInputElement;
    const expectedSlugPrefix = name.value
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "");

    expect(name.value).not.toBe("");
    expect(slug.value).toMatch(
      new RegExp(`^${expectedSlugPrefix}-[a-z0-9]{4}$`),
    );
  });
});

// MUL-6050: the issue prefix used to be a read-only preview derived
// server-side from the workspace NAME, so every workspace named in Chinese
// (or Japanese, Korean, emoji…) was created as "WS" with no way to change it
// in the create flow. It now derives from the slug — which the same form
// already forces the user to pick in ASCII — and is editable here.
describe("StepWorkspace — issue prefix", () => {
  const prefixInput = () =>
    screen.getByLabelText("Issue prefix") as HTMLInputElement;

  it("starts the name from the person's own name, with URL and prefix following it", () => {
    authUser.name = "Trường Mẫu Giáo Hoa Sen";
    try {
      renderStep({ existing: null, disabled: false });

      expect(screen.getByLabelText("Workspace name")).toHaveValue("Trường Mẫu Giáo Hoa Sen");
      expect(screen.getByLabelText("URL")).toHaveValue("truong-mau-giao-hoa-sen");
      expect(prefixInput()).toHaveValue("TRUO");
    } finally {
      authUser.name = "";
    }
  });

  it("derives the prefix from the slug, not the name", () => {
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "Acme Inc" },
    });

    // Slug auto-filled to "acme-inc" → first 4 alphanumerics, uppercased.
    expect(prefixInput().value).toBe("ACME");
    expect(screen.getByText("ACME-123")).toBeInTheDocument();
  });

  // A Chinese name fills the whole form on its own: the URL romanizes from
  // the name, and the prefix follows the URL like any other name would.
  it("fills the URL and prefix from a Chinese name", () => {
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "蜘蛛侠" },
    });

    expect(screen.getByLabelText("URL")).toHaveValue("zhizhuxia");
    expect(prefixInput()).toHaveValue("ZHIZ");
    expect(screen.getByText("ZHIZ-123")).toBeInTheDocument();
    expect(screen.queryByText(/WS/)).not.toBeInTheDocument();
  });

  // Romanization only covers Han, so kana / Hangul / emoji names still reach
  // the empty state. Nothing may advertise a prefix there — "WS" in
  // particular is the string this issue exists to remove.
  it("shows no prefix at all when the name romanizes to nothing", () => {
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "スパイダーマン" },
    });

    expect(screen.getByLabelText("URL")).toHaveValue("");
    expect(prefixInput()).toHaveValue("");
    expect(prefixInput().placeholder).toBe("");
    expect(screen.queryByText(/WS/)).not.toBeInTheDocument();
    expect(screen.queryByText(/-123/)).not.toBeInTheDocument();
    // The hint takes the example line's place so the field isn't a bare box.
    expect(
      screen.getByText("Set the URL above and issue numbers will follow it", {
        exact: false,
      }),
    ).toBeInTheDocument();

    // …and the moment a URL exists, the prefix follows it.
    fireEvent.change(screen.getByLabelText("URL"), {
      target: { value: "spider" },
    });
    expect(prefixInput()).toHaveValue("SPID");
    expect(screen.getByText("SPID-123")).toBeInTheDocument();
  });

  it("follows a hand-typed URL over the romanized one", () => {
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "前端团队" },
    });
    expect(prefixInput().value).toBe("QIAN");

    // Overriding the URL re-derives the prefix from what the user chose.
    fireEvent.change(screen.getByLabelText("URL"), {
      target: { value: "frontend" },
    });

    expect(prefixInput().value).toBe("FRON");
    expect(prefixInput().value).not.toBe("WS");
  });

  it("stops following the slug once the user edits it, and normalizes input", () => {
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "Acme Inc" },
    });
    fireEvent.change(prefixInput(), { target: { value: "fe-team!" } });

    // Uppercased, non-alphanumerics dropped — matching the server's
    // `^[A-Z0-9]{1,10}$` rule and the settings tab's guardrail.
    expect(prefixInput().value).toBe("FETEAM");

    // A later slug edit must not clobber the user's choice.
    fireEvent.change(screen.getByLabelText("URL"), {
      target: { value: "acme-corp" },
    });
    expect(prefixInput().value).toBe("FETEAM");
    expect(screen.getByText("FETEAM-123")).toBeInTheDocument();
  });

  it("submits the prefix the user was shown", () => {
    mockCreateMutate.mockClear();
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "前端团队" },
    });
    fireEvent.change(screen.getByLabelText("URL"), {
      target: { value: "frontend" },
    });
    fireEvent.change(prefixInput(), { target: { value: "fe" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create 前端团队$/ }));

    expect(mockCreateMutate).toHaveBeenCalledTimes(1);
    expect(mockCreateMutate.mock.calls[0]![0]).toEqual({
      name: "前端团队",
      slug: "frontend",
      issue_prefix: "FE",
    });
  });

  it("falls back to the slug-derived default when the field is cleared", () => {
    mockCreateMutate.mockClear();
    renderStep({ existing: null, disabled: false });

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "Acme Inc" },
    });
    fireEvent.change(prefixInput(), { target: { value: "" } });

    // Empty input doesn't block the CTA: the placeholder already shows the
    // default that will be used, so submitting an empty field can't surprise.
    expect(prefixInput().placeholder).toBe("ACME");
    fireEvent.click(screen.getByRole("button", { name: /^Create Acme Inc$/ }));

    expect(mockCreateMutate.mock.calls[0]![0]).toMatchObject({
      issue_prefix: "ACME",
    });
  });
});

describe("StepWorkspace — tenant selection and errors", () => {
  const EXISTING_WITH_TENANT: Workspace = {
    ...EXISTING_WORKSPACE,
    tenant_id: "tenant-1",
  };

  function expandCreateCard() {
    fireEvent.click(
      screen.getByRole("radio", { name: /create a new workspace/i }),
    );
  }

  it("shows the same-tenant switch only when the existing workspace has a tenant_id", () => {
    renderStep({ existing: null, disabled: false });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();

    cleanup();
    renderStep({ existing: EXISTING_WORKSPACE, disabled: false });
    expandCreateCard();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();

    cleanup();
    renderStep({ existing: EXISTING_WITH_TENANT, disabled: false });
    expandCreateCard();
    const sameTenantSwitch = screen.getByRole("switch", {
      name: "Same tenant as Acme",
    });
    expect(sameTenantSwitch).toBeInTheDocument();
    expect(sameTenantSwitch).not.toBeChecked();
  });

  it("sends tenant_id when the switch is on", () => {
    renderStep({ existing: EXISTING_WITH_TENANT, disabled: false });
    expandCreateCard();

    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "Beta" },
    });

    fireEvent.click(screen.getByRole("button", { name: /^Create Beta$/ }));
    expect(mockCreateMutate.mock.calls[0]![0]).toEqual({
      name: "Beta",
      slug: "beta",
      issue_prefix: "BETA",
    });
    expect("tenant_id" in mockCreateMutate.mock.calls[0]![0]).toBe(false);

    const sameTenantSwitch = screen.getByRole("switch", {
      name: "Same tenant as Acme",
    });
    fireEvent.click(sameTenantSwitch);
    expect(sameTenantSwitch).toBeChecked();

    fireEvent.click(screen.getByRole("button", { name: /^Create Beta$/ }));
    expect(mockCreateMutate.mock.calls[1]![0]).toEqual({
      name: "Beta",
      slug: "beta",
      issue_prefix: "BETA",
      tenant_id: "tenant-1",
    });
  });

  it("maps plan_limit_reached for max_workspaces to the limit toast", () => {
    mockCreateMutate.mockImplementationOnce((_data, opts) => {
      opts?.onError?.(
        new PlanLimitReachedError(
          "tenant workspace limit reached",
          "Payment Required",
          {
            code: "plan_limit_reached",
            gate: "max_workspaces",
            limit: 1,
            used: 1,
          },
          { gate: "max_workspaces", limit: 1, used: 1 },
        ),
      );
    });
    mockCreateMutate.mockImplementationOnce((_data, opts) => {
      opts?.onError?.(
        new ApiError("limit reached", 402, "Payment Required", {
          code: "plan_limit_reached",
          gate: "max_workspaces",
        }),
      );
    });
    mockCreateMutate.mockImplementationOnce((_data, opts) => {
      opts?.onError?.(
        new PlanLimitReachedError(
          "agent limit reached",
          "Payment Required",
          {
            code: "plan_limit_reached",
            gate: "agents",
            limit: 3,
            used: 3,
          },
          { gate: "agents", limit: 3, used: 3 },
        ),
      );
    });

    renderStep({ existing: null, disabled: false });
    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "Beta" },
    });

    fireEvent.click(screen.getByRole("button", { name: /^Create Beta$/ }));
    expect(mockToastError).toHaveBeenNthCalledWith(
      1,
      "This tenant reached its workspace limit",
    );

    fireEvent.click(screen.getByRole("button", { name: /^Create Beta$/ }));
    expect(mockToastError).toHaveBeenNthCalledWith(
      2,
      "This tenant reached its workspace limit",
    );

    fireEvent.click(screen.getByRole("button", { name: /^Create Beta$/ }));
    expect(mockToastError).toHaveBeenNthCalledWith(3, "agent limit reached");
  });

  it("404 tenant_not_found shows the generic create-failed toast", () => {
    mockCreateMutate.mockImplementation((_data, opts) => {
      opts?.onError?.(
        new ApiError("tenant not found", 404, "Not Found", {
          error: "tenant not found",
          code: "tenant_not_found",
        }),
      );
    });

    renderStep({ existing: EXISTING_WITH_TENANT, disabled: false });
    expandCreateCard();
    fireEvent.change(screen.getByLabelText("Workspace name"), {
      target: { value: "Beta" },
    });
    fireEvent.click(
      screen.getByRole("switch", { name: "Same tenant as Acme" }),
    );
    fireEvent.click(screen.getByRole("button", { name: /^Create Beta$/ }));

    expect(mockToastError).toHaveBeenCalledTimes(1);
    expect(mockToastError).toHaveBeenCalledWith("Failed to create workspace");
  });
});
