import { z } from "zod";

/**
 * Wire shape mirrors `ZaloInstallationResponse` in
 * `server/internal/handler/zalo_fork.go`. New fields added by the backend
 * default to optional so older clients keep parsing responses cleanly.
 */
export const ZaloInstallationSchema = z
  .object({
    id: z.string(),
    workspace_id: z.string().default(""),
    agent_id: z.string().default(""),
    bot_id: z.string().default(""),
    bot_name: z.string().default(""),
    mode: z.string().default(""),
    installer_user_id: z.string().default(""),
    status: z.string().default("revoked"),
    installed_at: z.string().default(""),
    created_at: z.string().default(""),
    updated_at: z.string().default(""),
    error: z.string().optional(),
    delivery_state: z.enum(["ok", "error"]).catch("ok").default("ok"),
    last_delivery_error: z.string().catch("").default(""),
  })
  .loose();

export type ZaloInstallation = z.infer<typeof ZaloInstallationSchema>;

export const EMPTY_ZALO_INSTALLATION: ZaloInstallation = {
  id: "",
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
  delivery_state: "ok",
  last_delivery_error: "",
};

export const ListZaloInstallationsResponseSchema = z
  .object({
    installations: z.array(ZaloInstallationSchema).default([]),
    configured: z.boolean().default(false),
    install_supported: z.boolean().optional(),
  })
  .loose();

export type ListZaloInstallationsResponse = z.infer<
  typeof ListZaloInstallationsResponseSchema
>;

export const EMPTY_LIST_ZALO_INSTALLATIONS_RESPONSE: ListZaloInstallationsResponse =
  {
    installations: [],
    configured: false,
  };

export interface RegisterZaloRequest {
  bot_token: string;
}

export const RedeemZaloBindingTokenResponseSchema = z
  .object({
    workspace_id: z.string().default(""),
    installation_id: z.string().default(""),
    zalo_user_id: z.string().default(""),
  })
  .loose();

export type RedeemZaloBindingTokenResponse = z.infer<
  typeof RedeemZaloBindingTokenResponseSchema
>;

export const EMPTY_REDEEM_ZALO_BINDING_TOKEN_RESPONSE: RedeemZaloBindingTokenResponse =
  {
    workspace_id: "",
    installation_id: "",
    zalo_user_id: "",
  };

export const ZaloJobNoticePreferenceSchema = z
  .object({
    linked: z.boolean().default(false),
    enabled: z.boolean().default(true),
    include_summary: z.boolean().default(true),
  })
  .loose();

export type ZaloJobNoticePreference = z.infer<
  typeof ZaloJobNoticePreferenceSchema
>;

export const EMPTY_ZALO_JOB_NOTICE_PREFERENCE: ZaloJobNoticePreference = {
  linked: false,
  enabled: true,
  include_summary: true,
};

export interface UpdateZaloJobNoticePreferenceRequest {
  enabled: boolean;
  include_summary: boolean;
}
