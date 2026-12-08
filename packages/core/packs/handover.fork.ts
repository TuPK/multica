// The handover sheet of a request (profession packs, spec 9). The server builds it from the request's own rows, so this
// schema names only what the sheet carries: never comment text, and never a credential number.
import { queryOptions } from "@tanstack/react-query";
import { z } from "zod";
import { api, ApiError } from "../api";
import { parseWithFallback } from "../api/schema";

export const HANDOVER_FORMAT = "delegora-handover/1";
export const HANDOVER_STATES = ["open", "completed"] as const;
export const HANDOVER_RESULTS = ["pass", "fail", "blocked", "pending"] as const;
export const HANDOVER_RULE_STATUSES = ["current", "changed", "withdrawn", "unknown"] as const;

const nullableText = z.string().nullable().default(null);

export const handoverSchema = z.object({
  format: z.string(),
  generated_at: z.string(),
  // A state or result this client does not know reads as the safe default: still open, not yet checked.
  state: z.enum(HANDOVER_STATES).catch("open"),
  work: z.object({
    issue_id: z.string(),
    identifier: z.string().default(""),
    title: z.string().default(""),
    project_id: nullableText,
    project_title: nullableText,
    done_at: nullableText,
  }),
  performers: z
    .array(
      z.object({
        type: z.string(),
        id: z.string(),
        name: z.string().default(""),
        provider: z.string().default(""),
        model: z.string().default(""),
        step: z.string().default(""),
      }),
    )
    .default([]),
  checks: z
    .array(
      z.object({
        step: z.string(),
        task: z.string(),
        title: z.string().default(""),
        result: z.enum(HANDOVER_RESULTS).catch("pending"),
        checker_name: z.string().default(""),
        closed_at: nullableText,
      }),
    )
    .default([]),
  rules: z
    .array(
      z.object({
        regulation: z.string(),
        code: z.string(),
        cited_version: z.string().default(""),
        // A status this client does not know cannot be checked, so it reads as unknown.
        status: z.enum(HANDOVER_RULE_STATUSES).catch("unknown"),
        text: z.string().default(""),
      }),
    )
    .default([]),
  signoff: z
    .object({
      name: z.string().default(""),
      // Kept as written: a kind this client does not know is shown as the server names it.
      credential_kind: z.string().default(""),
      signed_at: z.string(),
    })
    .nullable()
    .default(null),
  durable: z.unknown().nullable().default(null),
  truncated: z.boolean().default(false),
});

export type Handover = z.infer<typeof handoverSchema>;
export type HandoverCheck = Handover["checks"][number];
export type HandoverRule = Handover["rules"][number];

export const handoverKeys = {
  issue: (wsId: string, issueId: string) => ["handover", wsId, issueId] as const,
};

/**
 * The sheet of a request, or null when the request has none (the route answers 404 for a request without a flow or a
 * sign-off, and while profession_packs is off). A malformed sheet also reads as null, so the page shows no sheet
 * rather than a broken one.
 */
export function issueHandoverOptions(wsId: string, issueId: string) {
  return queryOptions({
    queryKey: handoverKeys.issue(wsId, issueId),
    queryFn: async (): Promise<Handover | null> => {
      try {
        const raw = await api.request(`/api/issues/${encodeURIComponent(issueId)}/handover`);
        return parseWithFallback<Handover | null>(raw, handoverSchema, null, {
          endpoint: "GET /api/issues/:id/handover",
        });
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null;
        throw err;
      }
    },
    enabled: wsId !== "" && issueId !== "",
  });
}
