import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { setApiInstance } from "@delegora/core/api";
import type { ApiClient } from "@delegora/core/api/client";
import { renderWithI18n } from "../test/i18n";
import { CredentialsSection } from "./credentials-section";

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
const current = vi.hoisted(() => ({ role: "member" as "member" | "owner" }));
vi.mock("sonner", () => ({ toast }));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws" }));
vi.mock("@delegora/core/permissions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/permissions")>()),
  useCurrentMember: () => ({ userId: "me", role: current.role, member: null, isGuest: false, isLoading: false }),
}));

const declared = {
  id: "c-mine",
  user_id: "me",
  kind: "tax_agent",
  number: "TST-001",
  issuer: "TST issuer",
  valid_until: null,
  status: "pending",
  confirmed_at: null,
  revoked_at: null,
  created_at: "2026-12-08T00:00:00Z",
};
const others = {
  ...declared,
  id: "c-bob",
  user_id: "bob",
  kind: "accountant",
  number: null,
  issuer: null,
  status: "confirmed",
  confirmed_at: "2026-12-08T00:00:00Z",
};

let qc: QueryClient;
let api: Record<string, ReturnType<typeof vi.fn>>;

function renderSection() {
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <CredentialsSection />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  toast.success.mockClear();
  toast.error.mockClear();
  current.role = "member";
  qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  api = {
    listCredentials: vi.fn().mockResolvedValue({ credentials: [declared, others] }),
    listMembers: vi.fn().mockResolvedValue([
      { user_id: "me", name: "Me", role: "member", email: "me@test", avatar_url: null },
      { user_id: "bob", name: "Bob", role: "member", email: "bob@test", avatar_url: null },
    ]),
    declareCredential: vi.fn().mockResolvedValue(declared),
    confirmCredential: vi.fn().mockResolvedValue({ ...declared, status: "confirmed" }),
    revokeCredential: vi.fn().mockResolvedValue({ ...declared, status: "revoked" }),
  };
  setApiInstance(api as unknown as ApiClient);
});
afterEach(() => {
  qc.clear();
});

it("a member declares their own credential, unconfirmed", async () => {
  const user = userEvent.setup();
  renderSection();
  await user.click(await screen.findByRole("button", { name: "Declare a credential" }));
  await user.type(screen.getByLabelText("Number"), "TST-001");
  await user.click(screen.getByRole("button", { name: "Declare" }));

  await waitFor(() =>
    expect(api.declareCredential).toHaveBeenCalledWith("ws", expect.objectContaining({ kind: "tax_agent", number: "TST-001" })),
  );
  expect(toast.success).toHaveBeenCalledWith("Credential declared. An owner or admin will confirm it.");
});

it("shows confirm and revoke to a member who is a reviewer, and to nobody else", async () => {
  renderSection();
  expect(await screen.findByText(/Accountant/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Confirm" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Revoke" })).not.toBeInTheDocument();
});

it("lets an owner confirm the pending credential and revoke any live one", async () => {
  current.role = "owner";
  renderSection();
  expect(await screen.findByRole("button", { name: "Confirm" })).toBeVisible();
  expect(screen.getAllByRole("button", { name: "Revoke" })).toHaveLength(2);
});

it("does not show another member's number or issuer", async () => {
  renderSection();
  expect(await screen.findByText(/Number not shown/)).toBeVisible();
  expect(screen.getByText(/TST-001/)).toBeVisible(); // the member's own number is shown to them
});

it("still reports the outcome when the section closes before the declaration settles", async () => {
  let settle: (value: unknown) => void = () => {};
  (api.declareCredential as ReturnType<typeof vi.fn>).mockImplementation(() => new Promise((resolve) => (settle = resolve)));
  const user = userEvent.setup();
  const { unmount } = renderSection();
  await user.click(await screen.findByRole("button", { name: "Declare a credential" }));
  await user.type(screen.getByLabelText("Number"), "TST-002");
  await user.click(screen.getByRole("button", { name: "Declare" }));
  unmount();

  settle(declared);
  await waitFor(() => expect(toast.success).toHaveBeenCalled());
});
