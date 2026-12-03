// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  captureEvent: vi.fn(),
}));

vi.mock("../analytics", () => ({
  captureEvent: mocks.captureEvent,
}));

import {
  trackSimpleJobStarted,
  trackSimpleProfessionSelected,
  trackSimpleTaskMarkedDone,
  trackSimpleTeamInstallFinished,
} from "./analytics";

describe("simple analytics wrappers", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("emits simple_profession_selected with only profession", () => {
    trackSimpleProfessionSelected("teacher");
    trackSimpleProfessionSelected("real_estate");

    expect(mocks.captureEvent).toHaveBeenNthCalledWith(
      1,
      "simple_profession_selected",
      { profession: "teacher" },
    );
    expect(mocks.captureEvent).toHaveBeenNthCalledWith(
      2,
      "simple_profession_selected",
      { profession: "real_estate" },
    );
    expect(Object.keys(mocks.captureEvent.mock.calls[0]![1]!)).toEqual(["profession"]);
  });

  it("emits simple_job_started with only job_id", () => {
    trackSimpleJobStarted("teacher_test");

    expect(mocks.captureEvent).toHaveBeenCalledTimes(1);
    expect(mocks.captureEvent).toHaveBeenCalledWith("simple_job_started", {
      job_id: "teacher_test",
    });
    expect(Object.keys(mocks.captureEvent.mock.calls[0]![1]!)).toEqual(["job_id"]);
  });

  it("emits simple_team_install_finished with only job_id and ok", () => {
    trackSimpleTeamInstallFinished("teacher_test", true);
    trackSimpleTeamInstallFinished("broker_listing", false);

    expect(mocks.captureEvent).toHaveBeenNthCalledWith(
      1,
      "simple_team_install_finished",
      { job_id: "teacher_test", ok: true },
    );
    expect(mocks.captureEvent).toHaveBeenNthCalledWith(
      2,
      "simple_team_install_finished",
      { job_id: "broker_listing", ok: false },
    );
    expect(Object.keys(mocks.captureEvent.mock.calls[0]![1]!).sort()).toEqual([
      "job_id",
      "ok",
    ]);
  });

  it("emits simple_task_marked_done without properties", () => {
    trackSimpleTaskMarkedDone();

    expect(mocks.captureEvent).toHaveBeenCalledTimes(1);
    expect(mocks.captureEvent).toHaveBeenCalledWith("simple_task_marked_done");
  });
});
