// @vitest-environment node
import { describe, expect, it } from "vitest";
import { visibleJobCards, visibleSquadTemplates } from "./visibility.fork";

const squads = [{ id: "kv_accounting" }, { id: "kv_household_tax" }, { id: "pack_maintenance" }, { id: "research_lab" }];
const jobs = [{ id: "broker_listing" }, { id: "hkd_period_return" }];

describe("profession pack templates while the flag is off", () => {
  it("hides the squads a profession pack adds and keeps the rest in order", () => {
    expect(visibleSquadTemplates(squads, false).map((s) => s.id)).toEqual(["kv_accounting", "research_lab"]);
  });

  it("hides the job cards a profession pack adds", () => {
    expect(visibleJobCards(jobs, false).map((j) => j.id)).toEqual(["broker_listing"]);
  });
});

describe("profession pack templates while the flag is on", () => {
  it("shows every squad and job card", () => {
    expect(visibleSquadTemplates(squads, true)).toEqual(squads);
    expect(visibleJobCards(jobs, true)).toEqual(jobs);
  });

  it("returns a new list, so a caller never edits the catalog's array", () => {
    expect(visibleSquadTemplates(squads, true)).not.toBe(squads);
    expect(visibleJobCards(jobs, true)).not.toBe(jobs);
  });
});
