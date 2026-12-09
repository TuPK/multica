// @vitest-environment node
import { beforeEach, describe, expect, it } from "vitest";
import { useCompanyInsightsStore } from "./insights-store";

describe("company insights store", () => {
  beforeEach(() => {
    useCompanyInsightsStore.setState({
      days: 30,
      projectScope: "auto",
      projectStatusFilter: "all",
    });
  });

  it("defaults to 30 days, auto project scope, and all project statuses", () => {
    const state = useCompanyInsightsStore.getState();
    expect(state.days).toBe(30);
    expect(state.projectScope).toBe("auto");
    expect(state.projectStatusFilter).toBe("all");
  });

  it("updates period, project scope, and status filter independently", () => {
    useCompanyInsightsStore.getState().setDays(7);
    useCompanyInsightsStore.getState().setProjectScope("company");
    useCompanyInsightsStore.getState().setProjectStatusFilter("in_progress");

    const state = useCompanyInsightsStore.getState();
    expect(state.days).toBe(7);
    expect(state.projectScope).toBe("company");
    expect(state.projectStatusFilter).toBe("in_progress");
  });
});
