// @vitest-environment node
import { expect, it } from "vitest";
import { WakeupConditionSchema } from "./schemas.fork";

it("parses a stalled condition", () => {
  const condition = { type: "stalled", idle_minutes: 30 };
  expect(WakeupConditionSchema.parse(condition)).toEqual(condition);
});

it("rejects a stalled condition whose minutes are not a number", () => {
  expect(WakeupConditionSchema.safeParse({ type: "stalled", idle_minutes: "30" }).success).toBe(false);
});
