// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { parseWithFallback } from "@/lib/parse-response";
import {
  UserSchema,
  MemberListSchema,
  MemberWithUserSchema,
  ProjectSchema,
  EMPTY_TASK_MESSAGE_LIST,
  TaskMessageListSchema,
} from "./schemas";

afterEach(() => {
  vi.restoreAllMocks();
});

describe("project creator compatibility", () => {
  const project = {
    id: "project", workspace_id: "workspace", title: "Project", description: null,
    icon: null, status: "planned", priority: "none", lead_type: null, lead_id: null,
    created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
  };
  it.each([{}, { creator_type: null, creator_id: null }, { creator_type: 42, creator_id: {} }])("defaults missing or malformed creator fields: %j", (creator) => {
    const parsed = ProjectSchema.parse({ ...project, ...creator });
    expect(parsed.id).toBe("project");
    expect(parsed.creator_type).toBeNull();
    expect(parsed.creator_id).toBeNull();
  });
  it("preserves creator metadata", () => {
    expect(ProjectSchema.parse({ ...project, creator_type: "agent", creator_id: "agent" })).toMatchObject({ creator_type: "agent", creator_id: "agent" });
  });
});

describe("TaskMessageListSchema", () => {
  it("keeps an incomplete row renderable with safe defaults", () => {
    const parsed = TaskMessageListSchema.parse([
      {
        type: "future_event",
        task_id: 42,
        seq: "first",
        content: { malformed: true },
        input: "not-an-object",
      },
    ]);

    expect(parsed).toEqual([
      expect.objectContaining({
        type: "text",
        task_id: "",
        seq: 0,
        content: undefined,
        input: undefined,
      }),
    ]);
  });

  it("falls back to an empty transcript for a malformed response root", () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});

    expect(
      parseWithFallback(
        { messages: "not-an-array" },
        TaskMessageListSchema,
        EMPTY_TASK_MESSAGE_LIST,
        { endpoint: "GET /api/tasks/:id/messages" },
      ),
    ).toEqual([]);
  });
});

describe("MemberWithUserSchema", () => {
  const baseMember = {
    id: "member-1",
    workspace_id: "ws-1",
    user_id: "user-1",
    created_at: "2026-01-01T00:00:00Z",
    name: "Alex",
    email: "alex@example.com",
    avatar_url: null,
  };

  it.each(["owner", "admin", "member", "viewer"] as const)(
    "preserves known role %s",
    (role) => {
      expect(MemberWithUserSchema.parse({ ...baseMember, role }).role).toBe(role);
    },
  );

  it.each(["", undefined, 42])(
    "maps unknown or missing role %j to viewer (fail-closed read-only)",
    (role) => {
      expect(MemberWithUserSchema.parse({ ...baseMember, role }).role).toBe("viewer");
    },
  );
});

describe("MemberWithUserSchema role", () => {
  const member = {
    id: "m-1", workspace_id: "ws-1", user_id: "u-1", created_at: "2026-01-01T00:00:00Z",
    name: "Guest", email: "guest@example.com", avatar_url: null,
  };
  it.each(["owner", "admin", "member", "guest"] as const)("keeps the %s role", (role) => {
    expect(MemberWithUserSchema.parse({ ...member, role }).role).toBe(role);
  });
  it("does not fold a guest into a member (MUL-9420)", () => {
    const [parsed] = MemberListSchema.parse([{ ...member, role: "guest", project_ids: ["p-1"] }]);
    expect(parsed).toMatchObject({ role: "guest", project_ids: ["p-1"] });
  });
  it("falls back to viewer for an unknown role (fail-closed)", () => {
    expect(MemberWithUserSchema.parse({ ...member, role: "superuser" }).role).toBe("viewer");
  });
});

describe("UserSchema trial fields", () => {
  const base = { id: "user-1", name: "Ana", email: "ana@example.test" };

  it("reads an older server without trial keys as not expired", () => {
    const user = UserSchema.parse(base);
    expect(user.trial_expired).toBe(false);
    expect(user.trial_ends_at).toBeUndefined();
  });

  it("passes the server's trial state through", () => {
    const user = UserSchema.parse({
      ...base,
      trial_ends_at: "2026-03-17T00:00:00Z",
      trial_expired: true,
    });
    expect(user.trial_expired).toBe(true);
    expect(user.trial_ends_at).toBe("2026-03-17T00:00:00Z");
  });

  it("reads a malformed flag as not expired instead of dropping the user", () => {
    const user = UserSchema.parse({ ...base, trial_expired: "yes", trial_ends_at: 12 });
    expect(user.id).toBe("user-1");
    expect(user.trial_expired).toBe(false);
    expect(user.trial_ends_at).toBeUndefined();
  });
});
