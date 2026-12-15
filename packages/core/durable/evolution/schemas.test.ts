import { describe, expect, it } from "vitest";
import { parseAgentEvolution } from "./schemas";

describe("parseAgentEvolution", () => {
  it("reads a full response and keeps a null pass rate as null", () => {
    const got = parseAgentEvolution(
      {
        agent_id: "a1",
        since: "2026-09-21T00:00:00Z",
        weeks: 12,
        totals: { settled: 2, pass: 1, partial: 0, fail: 1, unverified: 0, pass_rate: 0.5 },
        series: [
          {
            week_start: "2026-12-07T00:00:00Z",
            settled: 2,
            pass: 1,
            partial: 0,
            fail: 1,
            unverified: 0,
            pass_rate: 0.5,
            avg_cost_micros: 1200,
          },
        ],
        projects: [
          {
            project_id: null,
            title: "",
            settled: 2,
            pass: 1,
            partial: 0,
            fail: 1,
            unverified: 0,
            pass_rate: null,
            first_settled_at: "2026-12-07T00:00:00Z",
            last_settled_at: "2026-12-08T00:00:00Z",
          },
        ],
      },
      "test",
    );
    expect(got.totals.pass_rate).toBe(0.5);
    expect(got.series[0]?.avg_cost_micros).toBe(1200);
    expect(got.projects[0]?.project_id).toBeNull();
  });

  it("falls back to an empty, unrated agent for a malformed response", () => {
    const got = parseAgentEvolution("not an object", "test");
    expect(got.totals.settled).toBe(0);
    expect(got.totals.pass_rate).toBeNull();
    expect(got.series).toEqual([]);
    expect(got.projects).toEqual([]);
  });

  it("drops one bad week without losing the others", () => {
    const got = parseAgentEvolution(
      {
        agent_id: "a1",
        since: "",
        weeks: 12,
        totals: { settled: 1 },
        series: [{ week_start: "2026-12-07T00:00:00Z", settled: 1, pass_rate: "oops" }, "bad row"],
        projects: [],
        recurring: [],
        works: [],
      },
      "test",
    );
    expect(got.series.length).toBeGreaterThanOrEqual(1);
    expect(got.series[0]?.week_start).toBe("2026-12-07T00:00:00Z");
  });

  it("reads repeated failures with their counts", () => {
    const got = parseAgentEvolution(
      {
        agent_id: "a1",
        since: "",
        weeks: 12,
        totals: { settled: 3 },
        series: [],
        projects: [],
        recurring: [
          {
            title: "Lesson: Write the spec",
            work_class: "general",
            verdict: "fail",
            fail_cause: "criteria",
            failed_checks: ["tests pass"],
            occurrences: 3,
            first_seen_at: "2026-12-01T00:00:00Z",
            last_seen_at: "2026-12-09T00:00:00Z",
          },
        ],
      },
      "test",
    );
    expect(got.recurring[0]?.occurrences).toBe(3);
    expect(got.recurring[0]?.failed_checks).toEqual(["tests pass"]);
  });

  it("gives no repeated failures when the response has none", () => {
    expect(parseAgentEvolution({}, "test").recurring).toEqual([]);
  });
});

describe("parseAgentEvolution steps", () => {
  it("defaults steps to insufficient when the response has none", () => {
    const got = parseAgentEvolution({ agent_id: "a1" }, "test");
    expect(got.steps.status).toBe("insufficient");
    expect(got.steps.first_pass_rate).toBeNull();
    expect(got.steps.projects).toEqual([]);
  });

  it("reads an unknown status as insufficient and keeps the rest", () => {
    const got = parseAgentEvolution(
      {
        agent_id: "a1",
        steps: {
          status: "amazing",
          settled: 7,
          first_pass_rate: 0.8,
          loops_per_story: 0.5,
          tokens_per_accepted_story: 1200,
          projects: [
            { project_id: "p1", title: "Shop", settled: 7, pass: 5, partial: 1, fail: 1, pass_rate: 0.7, first_settled_at: "2026-12-01T00:00:00Z", last_settled_at: "2026-12-10T00:00:00Z" },
            "junk",
          ],
          top_codes: [{ code: "missing_test", count: 3 }],
        },
      },
      "test",
    );
    expect(got.steps.status).toBe("insufficient");
    expect(got.steps.settled).toBe(7);
    expect(got.steps.first_pass_rate).toBe(0.8);
    expect(got.steps.projects).toHaveLength(1);
    expect(got.steps.top_codes).toEqual([{ code: "missing_test", count: 3 }]);
  });

  it("drops a malformed steps block without losing the rest of the response", () => {
    const got = parseAgentEvolution({ agent_id: "a1", steps: "broken", totals: { settled: 3, pass: 3 } }, "test");
    expect(got.steps.status).toBe("insufficient");
    expect(got.totals.settled).toBe(3);
  });
});
