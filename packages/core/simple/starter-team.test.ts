import { describe, expect, it } from "vitest";
import { SQUAD_ROLES, SQUAD_TEMPLATES } from "../squads/templates";
import { starterTeamFor, starterTeamTemplate } from "./starter-team";

describe("starterTeamFor", () => {
  it("gives teachers and real-estate brokers their starter team", () => {
    expect(starterTeamFor("teacher")).toBe("starter_teacher");
    expect(starterTeamFor("real_estate")).toBe("starter_realestate");
  });

  it("gives no starter team to other professions or no profession", () => {
    expect(starterTeamFor("engineer")).toBeNull();
    expect(starterTeamFor("healthcare")).toBeNull();
    expect(starterTeamFor(null)).toBeNull();
    expect(starterTeamFor(undefined)).toBeNull();
  });
});

describe("starter team templates", () => {
  it.each(["teacher", "real_estate"])("%s starter team is a lead and at most two members", (role) => {
    const template = starterTeamTemplate(role);
    expect(template).not.toBeNull();
    expect(template!.roles).toContain(template!.leader);
    expect(template!.roles.length).toBeLessThanOrEqual(3);
  });

  it.each(["teacher", "real_estate"])("%s starter team uses only known roles", (role) => {
    const template = starterTeamTemplate(role)!;
    for (const key of template.roles) expect(SQUAD_ROLES).toHaveProperty([key]);
  });

  it("is one of the squad templates the quickstart can install", () => {
    for (const role of ["teacher", "real_estate"]) {
      expect(SQUAD_TEMPLATES).toContain(starterTeamTemplate(role));
    }
  });
});
