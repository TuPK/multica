// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { QuickstartOutcome, SquadQuickstartClient } from "../squads/quickstart";
import { SQUAD_TEMPLATES } from "../squads/templates";
import type { AgentRuntime } from "../types";

const quickstart = vi.hoisted(() => ({ run: vi.fn() }));

vi.mock("../squads/quickstart", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../squads/quickstart")>()),
  runSquadQuickstart: quickstart.run,
}));

import { addSampleTeam } from "./add-sample-team";

const template = SQUAD_TEMPLATES[0]!;
const client = {} as SquadQuickstartClient;

function runtime(id: string, status: "online" | "offline", ownerId = "u-1"): AgentRuntime {
  return {
    id,
    name: id,
    status,
    owner_id: ownerId,
    visibility: "public",
  } as unknown as AgentRuntime;
}

function outcome(overrides: Partial<QuickstartOutcome> = {}): QuickstartOutcome {
  return {
    agents: [],
    squad: { id: "sq-9", status: "created", error: "" },
    workflow: { status: "skipped" },
    routines: [],
    sources: { status: "skipped", written: 0, failed: 0 },
    ...overrides,
  } as unknown as QuickstartOutcome;
}

describe("addSampleTeam", () => {
  beforeEach(() => {
    quickstart.run.mockReset();
  });

  it("installs nothing when no machine is online", async () => {
    const result = await addSampleTeam(client, template, {
      runtimes: [runtime("rt-1", "offline")],
      userId: "u-1",
    });

    expect(result).toEqual({ kind: "no_machine" });
    expect(quickstart.run).not.toHaveBeenCalled();
  });

  it("installs the team on an online machine", async () => {
    quickstart.run.mockResolvedValue(outcome());

    const result = await addSampleTeam(client, template, {
      runtimes: [runtime("rt-1", "online")],
      userId: "u-1",
    });

    expect(quickstart.run).toHaveBeenCalledTimes(1);
    expect(quickstart.run.mock.calls[0]![2]).toEqual({
      runtimeId: "rt-1",
      createWorkflow: false,
    });
    expect(result).toMatchObject({ kind: "installed", squadId: "sq-9" });
  });

  it("reports a failed install instead of a team id", async () => {
    quickstart.run.mockResolvedValue(
      outcome({ squad: { id: "", status: "failed", error: "boom" } } as Partial<QuickstartOutcome>),
    );

    const result = await addSampleTeam(client, template, {
      runtimes: [runtime("rt-1", "online")],
      userId: "u-1",
    });

    expect(result.kind).toBe("failed");
  });
});
