import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { resolveDesktopEmergencyLocale } from "./emergency-copy";

describe("resolveDesktopEmergencyLocale", () => {
  const originalLang = document.documentElement.lang;
  const originalDesktopAPI = window.desktopAPI;

  beforeEach(() => {
    window.localStorage.clear();
    document.documentElement.lang = "vi";
    window.desktopAPI = {
      ...(originalDesktopAPI ?? {}),
      systemLocale: "",
    } as typeof window.desktopAPI;
  });

  afterEach(() => {
    window.localStorage.clear();
    document.documentElement.lang = originalLang;
    window.desktopAPI = originalDesktopAPI;
  });

  it("uses explicit preferredLocale when provided", () => {
    expect(resolveDesktopEmergencyLocale("ja")).toBe("ja");
  });

  it("prefers persisted delegora-locale over index.html hardcoded lang='vi'", () => {
    window.localStorage.setItem("delegora-locale", "zh-Hans");
    expect(resolveDesktopEmergencyLocale()).toBe("zh-Hans");
  });

  it("falls back to desktopAPI.systemLocale before hardcoded lang='vi'", () => {
    window.desktopAPI = {
      ...(window.desktopAPI ?? {}),
      systemLocale: "zh_TW",
    } as typeof window.desktopAPI;
    expect(resolveDesktopEmergencyLocale()).toBe("zh-Hant");
  });

  it("does not misclassify kok as Korean", () => {
    window.desktopAPI = {
      ...(window.desktopAPI ?? {}),
      systemLocale: "kok-IN",
    } as typeof window.desktopAPI;
    expect(resolveDesktopEmergencyLocale()).toBe("vi");
  });

  it("resolves pt-BR and pt system locales to pt-BR", () => {
    window.desktopAPI = {
      ...(window.desktopAPI ?? {}),
      systemLocale: "pt_BR",
    } as typeof window.desktopAPI;
    expect(resolveDesktopEmergencyLocale()).toBe("pt-BR");
  });
});
