// @vitest-environment node
import { describe, expect, it } from "vitest";
import { parseWithFallback } from "../api/schema";
import {
  EMPTY_LIST_ZALO_INSTALLATIONS_RESPONSE,
  EMPTY_REDEEM_ZALO_BINDING_TOKEN_RESPONSE,
  EMPTY_ZALO_INSTALLATION,
  ListZaloInstallationsResponseSchema,
  RedeemZaloBindingTokenResponseSchema,
  ZaloInstallationSchema,
} from "./schema";

describe("Zalo schemas", () => {
  it("parses a full ZaloInstallation response including optional error", () => {
    const parsed = ZaloInstallationSchema.parse({
      id: "inst-1",
      workspace_id: "ws-1",
      agent_id: "agent-1",
      bot_id: "123456",
      bot_name: "Mika Bot",
      mode: "polling",
      installer_user_id: "user-1",
      status: "active",
      installed_at: "2026-12-01T00:00:00Z",
      created_at: "2026-12-01T00:00:00Z",
      updated_at: "2026-12-01T00:00:00Z",
      error: "token_rejected",
      future_field: "keep",
    });

    expect(parsed.id).toBe("inst-1");
    expect(parsed.bot_name).toBe("Mika Bot");
    expect(parsed.mode).toBe("polling");
    expect(parsed.status).toBe("active");
    expect(parsed.error).toBe("token_rejected");
    expect((parsed as Record<string, unknown>).future_field).toBe("keep");
  });

  it("applies safe defaults for missing optional fields", () => {
    const parsed = ZaloInstallationSchema.parse({ id: "inst-1" });
    expect(parsed).toEqual({
      id: "inst-1",
      workspace_id: "",
      agent_id: "",
      bot_id: "",
      bot_name: "",
      mode: "",
      installer_user_id: "",
      status: "revoked",
      installed_at: "",
      created_at: "",
      updated_at: "",
    });
  });

  it("falls back safely when ZaloInstallation payload is malformed", () => {
    const parsed = parseWithFallback(
      42,
      ZaloInstallationSchema,
      EMPTY_ZALO_INSTALLATION,
      { endpoint: "POST /api/workspaces/:id/zalo/install" },
    );
    expect(parsed).toEqual(EMPTY_ZALO_INSTALLATION);
  });

  it("falls back safely when ListZaloInstallationsResponse is malformed", () => {
    const parsed = parseWithFallback(
      "not-an-object",
      ListZaloInstallationsResponseSchema,
      EMPTY_LIST_ZALO_INSTALLATIONS_RESPONSE,
      { endpoint: "GET /api/workspaces/:id/zalo/installations" },
    );
    expect(parsed).toEqual(EMPTY_LIST_ZALO_INSTALLATIONS_RESPONSE);
  });

  it("falls back safely when RedeemZaloBindingTokenResponse is malformed", () => {
    const parsed = parseWithFallback(
      null,
      RedeemZaloBindingTokenResponseSchema,
      EMPTY_REDEEM_ZALO_BINDING_TOKEN_RESPONSE,
      { endpoint: "POST /api/zalo/binding/redeem" },
    );
    expect(parsed).toEqual(EMPTY_REDEEM_ZALO_BINDING_TOKEN_RESPONSE);
  });
});
