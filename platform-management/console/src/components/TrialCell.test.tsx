// @vitest-environment jsdom
import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { TrialCell } from "./TrialCell";

describe("TrialCell", () => {
  const now = Date.parse("2026-12-01T00:00:00Z");

  it("shows the days left until the trial ends without wrapping", () => {
    render(<TrialCell endsAt="2026-12-04T00:00:00Z" now={now} />);
    const daysLeft = screen.getByText("3 days left");
    const dateText = screen.getByText(new Date("2026-12-04T00:00:00Z").toLocaleDateString());
    expect(daysLeft).toHaveClass("whitespace-nowrap");
    expect(dateText).toHaveClass("whitespace-nowrap");
  });

  it("shows Expired once the trial has passed without wrapping", () => {
    render(<TrialCell endsAt="2026-11-28T00:00:00Z" now={now} />);
    expect(screen.getByText("Expired")).toHaveClass("whitespace-nowrap");
  });

  it("shows a dash for an account with no trial", () => {
    render(<TrialCell endsAt={null} now={now} />);
    expect(screen.getByText("-")).toBeInTheDocument();
  });
});
