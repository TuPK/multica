import { describe, expect, it } from "vitest";
import enOnboarding from "../locales/en/onboarding.json";
import enSimple from "../locales/en/simple.json";
import viOnboarding from "../locales/vi/onboarding.json";
import viSimple from "../locales/vi/simple.json";

// Words the simple interface must not show (docs/specs/non-tech-experience §5).
// Matched as whole words, so a longer word that merely contains one is not flagged.
const TECHNICAL_WORD = /\b(runtime|daemon|cli|backlog|token|model|mcp|pipeline|workflow|env)\b/i;

function leaves(value: unknown, path: string[] = []): Array<[string, string]> {
  if (typeof value === "string") return [[path.join("."), value]];
  if (value && typeof value === "object") {
    return Object.entries(value).flatMap(([key, child]) => leaves(child, [...path, key]));
  }
  return [];
}

describe("simple-mode copy", () => {
  it.each([
    ["en simple", enSimple],
    ["vi simple", viSimple],
  ])("keeps technical words out of %s", (_, namespace) => {
    const offenders = leaves(namespace).filter(([, text]) => TECHNICAL_WORD.test(text));
    expect(offenders).toEqual([]);
  });

  it.each([
    ["en onboarding interface", enOnboarding.questions.interface],
    ["vi onboarding interface", viOnboarding.questions.interface],
  ])("keeps technical words out of the %s group", (_, group) => {
    const offenders = leaves(group).filter(([, text]) => TECHNICAL_WORD.test(text));
    expect(offenders).toEqual([]);
  });
});
