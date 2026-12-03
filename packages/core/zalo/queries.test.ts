// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { zaloJobNoticePreferenceOptions, zaloKeys } from "./queries";

vi.mock("../api", () => ({
  api: {
    listZaloInstallations: vi.fn(),
    getJobNoticePreference: vi.fn(),
    updateJobNoticePreference: vi.fn(),
  },
}));

describe("Zalo query options", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("builds jobNoticePreference query options with wsId key and calls api.getJobNoticePreference", async () => {
    const expected = { linked: true, enabled: true, include_summary: false };
    vi.mocked(api.getJobNoticePreference).mockResolvedValue(expected);

    const opts = zaloJobNoticePreferenceOptions("ws-1");
    expect(opts.queryKey).toEqual(zaloKeys.jobNoticePreference("ws-1"));
    expect(opts.queryKey).toEqual(["zalo", "ws-1", "job-notice-preference"]);
    expect(opts.enabled).toBe(true);

    const result = await opts.queryFn!({} as never);
    expect(api.getJobNoticePreference).toHaveBeenCalledWith("ws-1");
    expect(result).toEqual(expected);
  });

  it("disables jobNoticePreference query when wsId is empty or enabled is false", () => {
    expect(zaloJobNoticePreferenceOptions("").enabled).toBe(false);
    expect(zaloJobNoticePreferenceOptions("ws-1", false).enabled).toBe(false);
  });
});
