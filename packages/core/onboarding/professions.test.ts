// @vitest-environment node
import { describe, expect, it } from "vitest";
import { SQUAD_TEMPLATES } from "../squads/templates";
import { recommendedSquadTemplates } from "./professions";

describe("recommendedSquadTemplates", () => {
  it.each([
    ["teacher", ["kv_education", "kv_teaching"]],
    ["real_estate", ["kv_realestate"]],
    ["healthcare", ["kv_health"]],
    ["shop_owner", ["kv_ecom", "kv_fnb"]],
    ["accountant", ["kv_accounting"]],
  ])("suggests the squads for %s", (role, expected) => {
    expect(recommendedSquadTemplates(role)).toEqual(expected);
  });

  it.each([
    "engineer",
    "product",
    "student",
    "other",
    "astronaut",
    "",
    "toString",
    "__proto__",
    null,
    undefined,
    42,
    {},
  ])("suggests nothing for %j", (role) => {
    expect(recommendedSquadTemplates(role)).toEqual([]);
  });

  it("only returns ids that exist in the squad catalog", () => {
    const known = new Set<string>(SQUAD_TEMPLATES.map((t) => t.id));
    for (const role of [
      "teacher",
      "real_estate",
      "healthcare",
      "shop_owner",
      "accountant",
    ]) {
      const ids = recommendedSquadTemplates(role);
      expect(ids.length).toBeGreaterThan(0);
      for (const id of ids) expect(known.has(id)).toBe(true);
    }
  });

  it("returns a fresh array each call", () => {
    const first = recommendedSquadTemplates("teacher");
    first.pop();
    expect(recommendedSquadTemplates("teacher")).toEqual(["kv_education", "kv_teaching"]);
  });
});
