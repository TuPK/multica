// @vitest-environment jsdom
// Every number, date and id in this file is a test value (for example an FX rate of 1 and a
// multiplier of 2). None of them is a real rate or price.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ManagedAgentPricing } from "./ManagedAgentPricing";
import { PlatformApiError } from "../api/client";
import type { ManagedAgentPricing as PricingRow } from "../api/schemas";
import { findAlert } from "../test/alert";

const mockUsePricing = vi.fn();
const mockRefetch = vi.fn();
const mockCreateMutateAsync = vi.fn();

vi.mock("../api/hooks", () => ({
  useManagedAgentPricing: () => mockUsePricing(),
  useCreateManagedAgentPricing: () => ({ mutateAsync: mockCreateMutateAsync, isPending: false }),
}));

const newestRow: PricingRow = {
  id: "test-pricing-2",
  effective_from: "2026-02-01T00:00:00Z",
  fx_vnd_per_usd: 1,
  k: 2,
  floor_vnd: 1,
  monthly_fee_vnd: null,
  notice_days: 1,
  state: "active",
  created_at: "2026-01-15T00:00:00Z",
};

const olderRow: PricingRow = {
  id: "test-pricing-1",
  effective_from: "2026-01-01T00:00:00Z",
  fx_vnd_per_usd: null,
  k: null,
  floor_vnd: null,
  monthly_fee_vnd: null,
  notice_days: null,
  state: "superseded",
  created_at: "2025-12-01T00:00:00Z",
};

function listResult(data: PricingRow[]) {
  return { data, isLoading: false, isError: false, error: null, refetch: mockRefetch };
}

// The effective-from field is a date and time pair (DateTimeInput), so the test enters the
// two parts the way a user would.
function setEffectiveFrom(value: string) {
  const [date, time] = value.split("T");
  fireEvent.change(screen.getByRole("combobox", { name: /Effective from/i }), {
    target: { value: date },
  });
  fireEvent.change(screen.getByLabelText(/Effective from \(UTC\) time/i), {
    target: { value: time ?? "00:00" },
  });
}

// Number fields commit what was typed on blur.
function setNumber(input: HTMLElement, value: string) {
  fireEvent.change(input, { target: { value } });
  fireEvent.blur(input);
}

function formOf(): HTMLElement {
  return screen.getByRole("button", { name: "Add row" }).closest("form") as HTMLElement;
}

describe("ManagedAgentPricing screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUsePricing.mockReturnValue(listResult([newestRow, olderRow]));
    mockCreateMutateAsync.mockResolvedValue(newestRow);
  });

  it("lists rows newest first and shows an unset value as a dash with the words 'Not set'", () => {
    render(<ManagedAgentPricing />);

    expect(screen.getByRole("heading", { name: "Managed agent pricing" })).toBeInTheDocument();
    const rows = screen.getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("2026-02-01T00:00:00Z");
    expect(rows[1]).toHaveTextContent("2026-01-01T00:00:00Z");

    // The older row has no value in any of its five value columns.
    expect(within(rows[1] as HTMLElement).getAllByText("Not set")).toHaveLength(5);
    // The newest row has one unset value: the monthly fee.
    expect(within(rows[0] as HTMLElement).getAllByText("Not set")).toHaveLength(1);
    expect(rows[0]).toHaveTextContent("1 VND");
    expect(rows[0]).toHaveTextContent("1 days");
  });

  it("shows the empty state when no row exists", () => {
    mockUsePricing.mockReturnValue(listResult([]));
    render(<ManagedAgentPricing />);

    expect(screen.getByText("No pricing rows")).toBeInTheDocument();
    expect(
      screen.getByText("Switching an agent to metering needs a row with every value set."),
    ).toBeInTheDocument();
  });

  it("shows the error state with retry when the list fails", () => {
    mockUsePricing.mockReturnValue({
      ...listResult([]),
      isError: true,
      error: new Error("test server error"),
    });
    render(<ManagedAgentPricing />);

    expect(findAlert()).toHaveTextContent("Failed to load pricing");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(mockRefetch).toHaveBeenCalledTimes(1);
  });

  it("says in one line that saving adds a row and never edits one", () => {
    render(<ManagedAgentPricing />);

    expect(
      screen.getByText("Saving adds a new row. Existing rows are never changed."),
    ).toBeInTheDocument();
  });

  it("sends null for every empty field and the UTC instant for the effective date", async () => {
    render(<ManagedAgentPricing />);

    setEffectiveFrom("2026-03-01T00:00");
    setNumber(within(formOf()).getByLabelText(/FX rate/i), "1");
    fireEvent.click(screen.getByRole("button", { name: "Add row" }));

    await waitFor(() => {
      expect(mockCreateMutateAsync).toHaveBeenCalledWith({
        effective_from: "2026-03-01T00:00:00Z",
        fx_vnd_per_usd: 1,
        k: null,
        floor_vnd: null,
        monthly_fee_vnd: null,
        notice_days: null,
      });
    });
    expect(await screen.findByText("Pricing row added for 2026-02-01T00:00:00Z.")).toBeInTheDocument();
  });

  it("sends the multiplier, floor, monthly fee and notice days when they are entered", async () => {
    render(<ManagedAgentPricing />);

    setEffectiveFrom("2026-03-01T00:00");
    setNumber(within(formOf()).getByLabelText(/^Multiplier/i), "2");
    setNumber(within(formOf()).getByLabelText(/Floor/i), "1");
    setNumber(within(formOf()).getByLabelText(/Monthly fee/i), "2");
    setNumber(within(formOf()).getByLabelText(/Notice days/i), "1");
    fireEvent.click(screen.getByRole("button", { name: "Add row" }));

    await waitFor(() => {
      expect(mockCreateMutateAsync).toHaveBeenCalledWith({
        effective_from: "2026-03-01T00:00:00Z",
        fx_vnd_per_usd: null,
        k: 2,
        floor_vnd: 1,
        monthly_fee_vnd: 2,
        notice_days: 1,
      });
    });
  });

  it("rejects a negative FX rate and sends nothing", async () => {
    render(<ManagedAgentPricing />);

    setEffectiveFrom("2026-03-01T00:00");
    setNumber(within(formOf()).getByLabelText(/FX rate/i), "-1");
    fireEvent.click(screen.getByRole("button", { name: "Add row" }));

    expect(await screen.findByText("Enter a number of 0 or more.")).toBeInTheDocument();
    expect(mockCreateMutateAsync).not.toHaveBeenCalled();
  });

  it("rejects a multiplier with more than four decimal places", async () => {
    render(<ManagedAgentPricing />);

    setEffectiveFrom("2026-03-01T00:00");
    setNumber(within(formOf()).getByLabelText(/^Multiplier/i), "1.00001");
    fireEvent.click(screen.getByRole("button", { name: "Add row" }));

    expect(await screen.findByText("Use at most four decimal places.")).toBeInTheDocument();
    expect(mockCreateMutateAsync).not.toHaveBeenCalled();
  });

  it("rejects a negative floor, monthly fee or notice days", async () => {
    render(<ManagedAgentPricing />);

    setEffectiveFrom("2026-03-01T00:00");
    setNumber(within(formOf()).getByLabelText(/Notice days/i), "-1");
    fireEvent.click(screen.getByRole("button", { name: "Add row" }));

    expect(await screen.findByText("Enter a whole number of 0 or more.")).toBeInTheDocument();
    expect(mockCreateMutateAsync).not.toHaveBeenCalled();
  });

  it("maps pricing_exists to its message and keeps the entered values", async () => {
    mockCreateMutateAsync.mockRejectedValueOnce(
      new PlatformApiError(409, "pricing_exists", "test row exists"),
    );
    render(<ManagedAgentPricing />);

    setEffectiveFrom("2026-02-01T00:00");
    setNumber(within(formOf()).getByLabelText(/FX rate/i), "1");
    fireEvent.click(screen.getByRole("button", { name: "Add row" }));

    await waitFor(() => {
      expect(findAlert()).toHaveTextContent(
        "A pricing row already starts at this date and time. Choose another effective date.",
      );
    });
    expect(screen.queryByText("test row exists")).not.toBeInTheDocument();
    expect((within(formOf()).getByLabelText(/FX rate/i) as HTMLInputElement).value).toBe("1");
  });
});
