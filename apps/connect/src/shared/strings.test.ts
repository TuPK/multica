import { describe, expect, it } from "vitest";
import { SUPPORTED_LOCALES } from "./locale";
import { STRINGS, type Strings } from "./strings";

describe("translations", () => {
  it("has a complete, non-empty set of strings for every supported locale", () => {
    const englishKeys = Object.keys(STRINGS.en).sort();
    for (const locale of SUPPORTED_LOCALES) {
      const keys = Object.keys(STRINGS[locale]).sort();
      expect(keys, locale).toEqual(englishKeys);
      for (const key of keys) {
        expect(STRINGS[locale][key as keyof Strings].trim(), `${locale}.${key}`).not.toBe("");
      }
    }
  });

  it("never uses the internal names in user-facing text", () => {
    for (const locale of SUPPORTED_LOCALES) {
      for (const text of Object.values(STRINGS[locale])) {
        expect(text, locale).not.toMatch(/daemon|runtime|\bCLI\b/i);
      }
    }
  });
});
