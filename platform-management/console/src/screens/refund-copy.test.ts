// @vitest-environment node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { vi as viDictionary } from "../i18n/vi";

// The console opens in Vietnamese, and an untranslated key renders in English. The refund
// screens are new, so every string they show must have a Vietnamese entry.
const FILES = [
  "./OrderRefundsDialog.tsx",
  "./NoticeRefundDialog.tsx",
  "./RefundForms.tsx",
  "./PaymentNotices.tsx",
  "../api/client.ts",
];

function literalsOf(file: string): string[] {
  let source = readFileSync(new URL(file, import.meta.url), "utf8");
  if (file.endsWith("client.ts")) {
    // client.ts holds many unrelated messages; only the refund mapper is checked here.
    const start = source.indexOf("export function getRefundErrorMessage");
    source = source.slice(start, source.indexOf("\n}\n", start));
  }
  const keys = new Set<string>();
  for (const m of source.matchAll(/\bt\(\s*"((?:[^"\\]|\\.)*)"/g)) keys.add(m[1]!.replace(/\\"/g, '"'));
  // Messages kept in lookup tables and translated where they are shown.
  for (const m of source.matchAll(/^\s+(?:[a-z_]+|"[a-z_]+"):\s*"((?:[^"\\]|\\.)*)",?$/gm)) keys.add(m[1]!.replace(/\\"/g, '"'));
  return [...keys];
}

describe("refund screens copy", () => {
  it("has a Vietnamese entry for every string of the refund screens", () => {
    const checked = FILES.flatMap(literalsOf);
    expect(checked.length).toBeGreaterThan(40);
    const missing: string[] = [];
    for (const file of FILES) {
      for (const key of literalsOf(file)) {
        // Table values of unrelated lookups (CSS-like words, ids) are not copy.
        if (!/\s/.test(key)) continue;
        if (!(key in viDictionary)) missing.push(`${file}: ${key}`);
      }
    }
    expect(missing).toEqual([]);
  });

  it("does not leave an English sentence as its own Vietnamese text", () => {
    const same = Object.entries(viDictionary).filter(
      ([key, value]) => key === value && /[a-z]{3,} [a-z]{3,}/.test(key),
    );
    expect(same).toEqual([]);
  });
});
