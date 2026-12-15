// @vitest-environment jsdom
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, renderHook } from "@testing-library/react";
import { configStore } from "../config";
import {
  FeatureFlagsProvider,
  FeatureFlagService,
  StaticProvider,
} from "../feature-flags";
import {
  isPilotProfession,
  resolveUiMode,
  SIMPLE_MODE_FLAG,
  useUiMode,
} from "./ui-mode";

const authState = vi.hoisted(() => ({
  user: null as { ui_mode?: unknown } | null,
}));

vi.mock("../auth", () => {
  const useAuthStore = Object.assign(
    (selector?: (s: typeof authState) => unknown) =>
      selector ? selector(authState) : authState,
    { getState: () => authState },
  );
  return { useAuthStore };
});

beforeEach(() => {
  configStore.getState().setFeatureFlags({});
  authState.user = null;
});

afterEach(() => {
  cleanup();
  configStore.getState().setFeatureFlags({});
});

describe("SIMPLE_MODE_FLAG", () => {
  it("matches the server feature flag key", () => {
    expect(SIMPLE_MODE_FLAG).toBe("simple_mode");
  });
});

describe("isPilotProfession", () => {
  it("accepts only teacher and real_estate", () => {
    expect(isPilotProfession("teacher")).toBe(true);
    expect(isPilotProfession("real_estate")).toBe(true);
  });

  it.each([
    "engineer",
    "healthcare",
    "shop_owner",
    "accountant",
    "other",
    "",
    null,
    undefined,
    42,
    {},
  ])("rejects %p", (value) => {
    expect(isPilotProfession(value)).toBe(false);
  });
});

describe("resolveUiMode", () => {
  it('returns "full" when the flag is off even if stored is "simple"', () => {
    expect(resolveUiMode(false, "simple")).toBe("full");
  });

  it('returns "simple" only when the flag is on and stored is "simple"', () => {
    expect(resolveUiMode(true, "simple")).toBe("simple");
  });

  it.each([
    ["full", "full"],
    ["undefined", undefined],
    ["unknown string", "x"],
    ["null", null],
    ["number", 1],
    ["object", { mode: "simple" }],
  ])('returns "full" when flag is on and stored is %s', (_label, stored) => {
    expect(resolveUiMode(true, stored)).toBe("full");
  });
});

describe("useUiMode", () => {
  it('returns "full" when flag is explicitly off even if user ui_mode is "simple"', () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: false });
    authState.user = { ui_mode: "simple" };
    const { result } = renderHook(() => useUiMode());
    expect(result.current).toBe("full");
  });

  it('returns "simple" by default when the flag is not loaded and user ui_mode is "simple"', () => {
    authState.user = { ui_mode: "simple" };
    const { result } = renderHook(() => useUiMode());
    expect(result.current).toBe("simple");
  });

  it('returns "simple" when config flag is on and user ui_mode is "simple"', () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    authState.user = { ui_mode: "simple" };
    const { result } = renderHook(() => useUiMode());
    expect(result.current).toBe("simple");
  });

  it('returns "full" when config flag is on and user ui_mode is missing or unknown', () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    authState.user = { ui_mode: "x" };
    expect(renderHook(() => useUiMode()).result.current).toBe("full");

    authState.user = {};
    expect(renderHook(() => useUiMode()).result.current).toBe("full");

    authState.user = null;
    expect(renderHook(() => useUiMode()).result.current).toBe("full");
  });

  it("reads FeatureFlagsProvider overrides when mounted", () => {
    const service = new FeatureFlagService(
      new StaticProvider({ [SIMPLE_MODE_FLAG]: { default: true } }),
    );
    authState.user = { ui_mode: "simple" };
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(FeatureFlagsProvider, { service, children });
    const { result } = renderHook(() => useUiMode(), { wrapper });
    expect(result.current).toBe("simple");
  });
});
