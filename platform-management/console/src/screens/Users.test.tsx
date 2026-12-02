// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { Users } from "./Users";
import { setLanguage } from "../i18n";

const mockUseUsers = vi.fn();
const mockExtendTrials = vi.hoisted(() => vi.fn());
const mockMe = vi.hoisted(() => ({ role: "system_admin" as string }));

vi.mock("../api/hooks", () => ({
  useUsers: (filters: { q?: string }) => mockUseUsers(filters),
  useMe: () => ({ data: { user_id: "u-admin", email: "admin@example.com", role: mockMe.role } }),
  useExtendUserTrials: () => ({ mutateAsync: mockExtendTrials, isPending: false }),
  useCreateUser: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useTenants: () => ({ data: [] }),
  useChangeUserStatus: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useRevokeUserSessions: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useResetUserMfa: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useDeleteAccountNow: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useAccountDeletePreview: () => ({ data: undefined, isLoading: false, isError: false, refetch: vi.fn() }),
}));

const mockUsersList = [
  {
    id: "u-1",
    email: "alice@example.com",
    name: "Alice",
    status: "active",
    memberships_count: 3,
    created_at: "2026-10-01T00:00:00Z",
  },
  {
    id: "u-2",
    email: "bob@example.com",
    name: "Bob",
    status: "suspended",
    memberships_count: 1,
    created_at: "2026-10-05T00:00:00Z",
  },
];

describe("Users screen", () => {
  beforeEach(() => {
    // The console opens in Vietnamese by default; these assertions read the English text.
    setLanguage("en");
    vi.clearAllMocks();
  });

  it("renders users list", () => {
    mockUseUsers.mockReturnValue({
      data: { users: mockUsersList, next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });

    render(<Users onSelectUser={vi.fn()} />);

    expect(screen.getByRole("heading", { name: "Users" })).toBeInTheDocument();
    expect(screen.getByText("alice@example.com")).toBeInTheDocument();
    expect(screen.getByText("Alice")).toBeInTheDocument();
    expect(screen.getByText("bob@example.com")).toBeInTheDocument();
    expect(screen.getByText("Bob")).toBeInTheDocument();
  });

  it("opens the user's detail when a row is clicked", () => {
    mockUseUsers.mockReturnValue({
      data: { users: mockUsersList, next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });
    const onSelect = vi.fn();

    render(<Users onSelectUser={onSelect} />);

    fireEvent.click(screen.getByText("alice@example.com"));

    expect(onSelect).toHaveBeenCalledWith("u-1");
  });

  it("does not open the detail when a row action is used", () => {
    mockUseUsers.mockReturnValue({
      data: { users: mockUsersList, next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });
    const onSelect = vi.fn();

    render(<Users onSelectUser={onSelect} />);

    fireEvent.click(screen.getByRole("button", { name: "Suspend account" }));

    expect(onSelect).not.toHaveBeenCalled();
  });

  it("handles loading, error, and empty states", () => {
    mockUseUsers.mockReturnValue({
      data: null,
      isLoading: true,
      isError: false,
      refetch: vi.fn(),
    });

    const { rerender } = render(<Users onSelectUser={vi.fn()} />);
    expect(screen.getByText("Loading users...")).toBeInTheDocument();

    mockUseUsers.mockReturnValue({
      data: null,
      isLoading: false,
      isError: true,
      error: new Error("Database error"),
      refetch: vi.fn(),
    });

    rerender(<Users onSelectUser={vi.fn()} />);
    expect(screen.getByText("Failed to load users")).toBeInTheDocument();
    expect(screen.getByText("Database error")).toBeInTheDocument();

    mockUseUsers.mockReturnValue({
      data: { users: [], next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });

    rerender(<Users onSelectUser={vi.fn()} />);
    expect(screen.getByText("No users found")).toBeInTheDocument();
  });

  it("offers Clear search when a search query returns no users", () => {
    mockUseUsers.mockReturnValue({
      data: { users: [], next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });

    render(<Users onSelectUser={vi.fn()} />);
    const input = screen.getByPlaceholderText("Search by email or name...");
    fireEvent.change(input, { target: { value: "missing@example.com" } });
    expect(mockUseUsers).toHaveBeenLastCalledWith({ q: "missing@example.com" });

    const clearButtons = screen.getAllByRole("button", { name: /Clear search/i });
    fireEvent.click(clearButtons[clearButtons.length - 1]!);
    expect(input).toHaveValue("");
    expect(mockUseUsers).toHaveBeenLastCalledWith({ q: undefined });
  });

  it("scrolls horizontally inside the table card without hiding columns", () => {
    mockUseUsers.mockReturnValue({
      data: { users: mockUsersList, next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });

    render(<Users onSelectUser={vi.fn()} />);

    for (const col of ["Email", "Name", "Status", "Workspaces", "Created", "Action"]) {
      expect(screen.getByRole("columnheader", { name: col })).toBeInTheDocument();
    }

    const table = screen.getByRole("table");
    const tableCard = table.closest(".astryx-card");
    expect(tableCard).not.toBeNull();
    expect(tableCard).toHaveClass("overflow-x-auto");
    expect(tableCard).toHaveClass("[&_th]:whitespace-nowrap");
    expect(tableCard).toHaveClass("[&_td]:[word-break:normal]");
    expect(table.closest(".astryx-table-scroll-wrapper")).not.toBeNull();
    expect(table.className).toMatch(/\bmin-w-/);

    // Text wraps inside its column instead of being clipped with an ellipsis.
    const emailEl = screen.getByText("alice@example.com");
    expect(emailEl).toHaveClass("break-all");
    expect(emailEl).not.toHaveClass("truncate");

    const aliceRow = emailEl.closest("tr") as HTMLElement;
    expect(within(aliceRow).getByText("Alice")).toHaveClass("min-w-32");
    expect(within(aliceRow).getByText("3")).toHaveClass("whitespace-nowrap");
    const createdText = new Date(mockUsersList[0]!.created_at).toLocaleString();
    expect(within(aliceRow).getByText(createdText)).toHaveClass("whitespace-nowrap");
  });
});

// Astryx controls mark a disabled button with aria-disabled, not the disabled attribute.
const isDisabledControl = (el: HTMLElement) =>
  el.hasAttribute("disabled") || el.getAttribute("aria-disabled") === "true";

describe("Users screen trial extension", () => {
  beforeEach(() => {
    setLanguage("en");
    vi.clearAllMocks();
    mockMe.role = "system_admin";
    mockUseUsers.mockReturnValue({
      data: { users: mockUsersList, next_cursor: null },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });
  });

  it("extends the trial of a selected account from the toolbar and reports the result", async () => {
    mockExtendTrials.mockResolvedValue({
      updated: [{ user_id: "u-1", trial_ends_at: "2030-05-13T07:08:09Z" }],
      skipped: [],
    });
    render(<Users onSelectUser={vi.fn()} />);

    const toolbarButton = screen.getByRole("button", { name: "Extend trial" });
    expect(isDisabledControl(toolbarButton)).toBe(true);

    fireEvent.click(screen.getByRole("checkbox", { name: "Select alice@example.com" }));
    expect(isDisabledControl(toolbarButton)).toBe(false);
    fireEvent.click(toolbarButton);

    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("heading", { name: "Extend trial" })).toBeInTheDocument();
    expect(within(dialog).getByText("alice@example.com")).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole("button", { name: "Extend trial" }));

    await waitFor(() =>
      expect(mockExtendTrials).toHaveBeenCalledWith({ userIds: ["u-1"], days: 7 }),
    );
    expect(await screen.findByText("Trial extended for alice@example.com.")).toBeInTheDocument();
  });

  it("reports the account that started a new trial separately from an extended one", async () => {
    mockExtendTrials.mockResolvedValue({
      updated: [
        { user_id: "u-1", trial_ends_at: "2030-05-13T07:08:09Z", new_trial: false },
        { user_id: "u-2", trial_ends_at: "2030-05-13T07:08:09Z", new_trial: true },
      ],
      skipped: [],
    });
    render(<Users onSelectUser={vi.fn()} />);

    fireEvent.click(screen.getByRole("checkbox", { name: "Select alice@example.com" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select bob@example.com" }));
    fireEvent.click(screen.getByRole("button", { name: "Extend trial" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Extend trial" }));

    expect(
      await screen.findByText("Trial started for bob@example.com. Trial extended for alice@example.com."),
    ).toBeInTheDocument();
  });

  it("says when a selected id matches no account", async () => {
    mockExtendTrials.mockResolvedValue({ updated: [], skipped: ["u-9"] });
    render(<Users onSelectUser={vi.fn()} />);

    fireEvent.click(screen.getByRole("checkbox", { name: "Select bob@example.com" }));
    fireEvent.click(screen.getByRole("button", { name: "Extend trial" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Extend trial" }));

    expect(await screen.findByText("No account found for u-9.")).toBeInTheDocument();
  });

  it("clamps a day count outside 1 to 365 when the field is committed", async () => {
    render(<Users onSelectUser={vi.fn()} />);
    fireEvent.click(screen.getByRole("checkbox", { name: "Select alice@example.com" }));
    fireEvent.click(screen.getByRole("button", { name: "Extend trial" }));
    const dialog = await screen.findByRole("dialog");
    const days = within(dialog).getByRole("spinbutton") as HTMLInputElement;

    // The field clamps at commit (blur or Enter), so a typed 0 becomes 1 and 400 becomes 365.
    fireEvent.change(days, { target: { value: "0" } });
    fireEvent.blur(days);
    expect(days.value).toBe("1");
    fireEvent.change(days, { target: { value: "400" } });
    fireEvent.blur(days);
    expect(days.value).toBe("365");
    expect(mockExtendTrials).not.toHaveBeenCalled();
  });

  it("gives an admin who is not a system admin no selection column and no trial control", () => {
    mockMe.role = "admin";
    render(<Users onSelectUser={vi.fn()} />);

    expect(screen.queryByRole("button", { name: "Extend trial" })).toBeNull();
    expect(screen.queryByRole("checkbox", { name: "Select alice@example.com" })).toBeNull();
  });

  it("shows the trial control and its result in Vietnamese when the console is in Vietnamese", async () => {
    setLanguage("vi");
    mockExtendTrials.mockResolvedValue({ updated: [{ user_id: "u-1", trial_ends_at: "2030-05-13T07:08:09Z" }], skipped: [] });
    render(<Users onSelectUser={vi.fn()} />);

    fireEvent.click(screen.getByRole("checkbox", { name: "Chọn alice@example.com" }));
    fireEvent.click(screen.getByRole("button", { name: "Gia hạn dùng thử" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Gia hạn dùng thử" }));

    expect(await screen.findByText("Đã gia hạn dùng thử cho alice@example.com.")).toBeInTheDocument();
    setLanguage("en");
  });
});
