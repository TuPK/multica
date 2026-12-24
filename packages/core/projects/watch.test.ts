// @vitest-environment node
import { describe, expect, it } from "vitest";
import { parseProjectWatch } from "./watch";

const finding = {
  id: "f1", issue_id: "i1", identifier: "ABC-1", title: "Build it", kind: "run_ended_open", group: "stalled",
  since: "2026-12-01T08:00:00Z", behind: 3, heal_count: 0, lead_wakes: 1, next_step: "lead",
};
const watch = {
  enabled: true, acting: false, state: "stalled", evaluated_at: "2026-12-01T08:30:00Z", monitoring_stopped: false, findings: [finding],
};

describe("parseProjectWatch", () => {
  it("reads a full response", () => {
    expect(parseProjectWatch(watch)).toEqual(watch);
  });

  it("reads missing findings as none", () => {
    const { findings: _, ...rest } = watch;
    expect(parseProjectWatch(rest)).toMatchObject({ enabled: true, state: "stalled", findings: [] });
  });

  it("keeps a kind it does not know and its row", () => {
    const got = parseProjectWatch({ ...watch, findings: [{ ...finding, kind: "made_up_later", group: "other", next_step: "robot" }] });
    expect(got.findings).toMatchObject([{ kind: "made_up_later", group: "stalled", next_step: "person" }]);
  });

  it("reads an unknown state as healthy and keeps the list", () => {
    expect(parseProjectWatch({ ...watch, state: "sideways" })).toMatchObject({ state: "healthy", findings: [{ id: "f1" }] });
  });

  it.each([null, "nope", { enabled: "yes" }, { ...watch, findings: "x" }])("turns a broken response off: %j", (raw) => {
    expect(parseProjectWatch(raw)).toMatchObject({ enabled: false, findings: [] });
  });
});
