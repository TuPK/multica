// @vitest-environment node
import { describe, expect, it } from "vitest";
import { isTrialExpired, trialWebUrl } from "./trial";

describe("isTrialExpired", () => {
  it("is true only for the server's trial_expired flag", () => {
    expect(isTrialExpired({ trial_expired: true })).toBe(true);
    expect(isTrialExpired({ trial_expired: false })).toBe(false);
    expect(isTrialExpired({})).toBe(false);
    expect(isTrialExpired(null)).toBe(false);
  });
});

describe("trialWebUrl", () => {
  it("opens the billing tab of the open workspace", () => {
    expect(trialWebUrl("https://app.example.test", "acme")).toBe(
      "https://app.example.test/acme/settings?tab=billing",
    );
  });

  it("opens the web create-workspace page when no workspace is open", () => {
    expect(trialWebUrl("https://app.example.test", null)).toBe(
      "https://app.example.test/workspaces/new",
    );
  });

  it("drops a trailing slash from the configured web URL", () => {
    expect(trialWebUrl("https://app.example.test//", "acme")).toBe(
      "https://app.example.test/acme/settings?tab=billing",
    );
  });

  it("encodes the slug so it cannot change the path", () => {
    expect(trialWebUrl("https://app.example.test", "a/b?c")).toBe(
      "https://app.example.test/a%2Fb%3Fc/settings?tab=billing",
    );
  });

  it("offers no link when the web URL is not configured", () => {
    expect(trialWebUrl(undefined, "acme")).toBeNull();
    expect(trialWebUrl("", null)).toBeNull();
  });
});
