// @vitest-environment jsdom
import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { TrialCell } from "./TrialCell";

describe("TrialCell", () => {
  const now = Date.parse("2026-12-01T00:00:00Z");

  it("shows the days left until the trial ends", () => {
    render(<TrialCell endsAt="2026-12-04T00:00:00Z" now={now} />);
    expect(screen.getByText("3 days left")).toBeInTheDocument();
  });

  it("shows Expired once the trial has passed", () => {
    render(<TrialCell endsAt="2026-11-28T00:00:00Z" now={now} />);
    expect(screen.getByText("Expired")).toBeInTheDocument();
  });

  it("shows a dash for an account with no trial", () => {
    render(<TrialCell endsAt={null} now={now} />);
    expect(screen.getByText("-")).toBeInTheDocument();
  });
});
