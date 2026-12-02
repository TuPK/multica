// @vitest-environment node
import { describe, expect, it } from "vitest";
import { simpleTaskState } from "./task-state";

describe("simpleTaskState", () => {
  it.each(["backlog", "todo", "in_progress"])(
    'maps %s to "working" when machine is online',
    (status) => {
      expect(simpleTaskState({ status, machineOffline: false })).toBe("working");
    },
  );

  it.each(["backlog", "todo", "in_progress"])(
    'maps %s to "waiting_machine" when machine is offline',
    (status) => {
      expect(simpleTaskState({ status, machineOffline: true })).toBe(
        "waiting_machine",
      );
    },
  );

  it.each(["in_review", "blocked"])(
    'maps %s to "needs_you" regardless of machine availability',
    (status) => {
      expect(simpleTaskState({ status, machineOffline: false })).toBe(
        "needs_you",
      );
      expect(simpleTaskState({ status, machineOffline: true })).toBe(
        "needs_you",
      );
    },
  );

  it('maps category "done" (and "completed") to "done"', () => {
    expect(
      simpleTaskState({ status: "custom_done", category: "done", machineOffline: false }),
    ).toBe("done");
    expect(
      simpleTaskState({ status: "done", category: "done", machineOffline: true }),
    ).toBe("done");
    expect(
      simpleTaskState({ status: "finished", category: "completed", machineOffline: false }),
    ).toBe("done");
  });

  it('maps category "closed" (and "canceled") to "cancelled"', () => {
    expect(
      simpleTaskState({ status: "custom_closed", category: "closed", machineOffline: false }),
    ).toBe("cancelled");
    expect(
      simpleTaskState({ status: "cancelled", category: "closed", machineOffline: true }),
    ).toBe("cancelled");
    expect(
      simpleTaskState({ status: "dropped", category: "canceled", machineOffline: false }),
    ).toBe("cancelled");
  });

  it('maps custom workflow status without category to "working" (or "waiting_machine" if offline)', () => {
    expect(
      simpleTaskState({ status: "gate_check", machineOffline: false }),
    ).toBe("working");
    expect(
      simpleTaskState({ status: "gate_check", machineOffline: true }),
    ).toBe("waiting_machine");
  });

  it('defaults unknown or missing status to "working"', () => {
    expect(
      simpleTaskState({ status: "something_unexpected", machineOffline: false }),
    ).toBe("working");
    expect(
      simpleTaskState({
        status: undefined as unknown as string,
        machineOffline: false,
      }),
    ).toBe("working");
  });
});
