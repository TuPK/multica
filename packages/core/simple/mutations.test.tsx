// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { issueWorkflowKeys } from "../issue-workflows/queries";
import { issueKeys } from "../issues/queries";
import { workspaceKeys } from "../workspace/queries";
import { useStartJob } from "./mutations";
import type { StartJobArgs, StartJobResult } from "./start-job";

const startJobMock = vi.hoisted(() => vi.fn());

vi.mock("./start-job", () => ({
  startJob: startJobMock,
}));

vi.mock("../api", () => ({
  api: { __fake: true },
}));

describe("useStartJob", () => {
  beforeEach(() => {
    startJobMock.mockReset();
  });

  it("calls startJob with api and invalidates agents, squads, issue workflows, and issues for wsId", async () => {
    const result: StartJobResult = { kind: "no_machine" };
    startJobMock.mockResolvedValueOnce(result);

    const qc = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(qc, "invalidateQueries");
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client: qc }, children);

    const { result: hook } = renderHook(() => useStartJob("ws-1"), { wrapper });
    const args = { job: { id: "teacher_test" } } as unknown as StartJobArgs;

    let returned: StartJobResult | undefined;
    await act(async () => {
      returned = await hook.current.mutateAsync(args);
    });

    expect(returned).toEqual(result);
    expect(startJobMock).toHaveBeenCalledWith({ __fake: true }, args);
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: workspaceKeys.agents("ws-1"),
    });
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: workspaceKeys.squads("ws-1"),
    });
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: issueWorkflowKeys.all("ws-1"),
    });
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: issueKeys.all("ws-1"),
    });
  });
});
