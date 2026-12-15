// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  listSquads: vi.fn(),
  listRuntimes: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: { listSquads: mocks.listSquads, listRuntimes: mocks.listRuntimes },
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (selector: (s: { user: { id: string } }) => unknown) =>
    selector({ user: { id: "u-1" } }),
}));

vi.mock("@delegora/core/hooks", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/hooks")>(
    "@delegora/core/hooks",
  );
  return { ...actual, useWorkspaceId: () => "ws-1" };
});

import { StarterTeamCard } from "./starter-team-card";

function renderCard(role: string | null) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <StarterTeamCard role={role} />
    </QueryClientProvider>,
    { locale: "vi" },
  );
}

describe("StarterTeamCard", () => {
  beforeEach(() => {
    mocks.listSquads.mockResolvedValue([]);
    mocks.listRuntimes.mockResolvedValue([]);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("shows nothing for a profession without a starter team", () => {
    const { container } = renderCard("engineer");
    expect(container).toBeEmptyDOMElement();
  });

  it("waits for a machine instead of offering an install", async () => {
    renderCard("teacher");

    expect(await screen.findByText(/Chờ máy/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Cài đội này" })).toBeNull();
  });

  it("offers the install once a machine is online", async () => {
    mocks.listRuntimes.mockResolvedValue([
      { id: "rt-1", name: "Máy 1", status: "online", owner_id: "u-1", visibility: "public" },
    ]);
    renderCard("teacher");

    expect(await screen.findByRole("button", { name: "Cài đội này" })).toBeEnabled();
  });

  it("shows nothing once the starter team is installed", async () => {
    mocks.listSquads.mockResolvedValue([
      { id: "sq-1", name: "Soạn bài giảng (Lesson Planning)", template_key: "starter_teacher", archived_at: null },
    ]);
    const { container } = renderCard("teacher");

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});
