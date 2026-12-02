// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  mark: vi.fn(),
  refreshMe: vi.fn(),
}));

vi.mock("../api", () => ({
  api: { markOnboardingCompleteAfterTrialExpiry: mocks.mark },
}));
vi.mock("../auth", () => ({
  useAuthStore: { getState: () => ({ refreshMe: mocks.refreshMe }) },
}));
vi.mock("../analytics", () => ({ setPersonProperties: vi.fn() }));

import { completeOnboardingAfterTrialExpiry } from "./store";

describe("completeOnboardingAfterTrialExpiry", () => {
  beforeEach(() => {
    mocks.mark.mockReset().mockResolvedValue({});
    mocks.refreshMe.mockReset().mockResolvedValue(undefined);
  });

  it("marks onboarding for the workspace, then refreshes the profile", async () => {
    const order: string[] = [];
    mocks.mark.mockImplementation(async () => void order.push("mark"));
    mocks.refreshMe.mockImplementation(async () => void order.push("refresh"));

    await completeOnboardingAfterTrialExpiry("ws-1");

    expect(mocks.mark).toHaveBeenCalledWith("ws-1");
    expect(order).toEqual(["mark", "refresh"]);
  });

  it("does not refresh when the server refuses", async () => {
    mocks.mark.mockRejectedValue(new Error("refused"));

    await expect(completeOnboardingAfterTrialExpiry("ws-1")).rejects.toThrow("refused");
    expect(mocks.refreshMe).not.toHaveBeenCalled();
  });
});
