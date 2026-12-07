// Professional credentials of workspace members (profession packs, spec 7.1). The server shows the number and the issuer
// only to the holder and to the owners and admins, so both are nullable here.
import { z } from "zod";

export const CREDENTIAL_KINDS = ["tax_agent", "accountant", "teacher", "real_estate_broker", "lawyer", "other"] as const;
export type CredentialKind = (typeof CREDENTIAL_KINDS)[number];

export const CREDENTIAL_STATUSES = ["pending", "confirmed", "expired", "revoked"] as const;
export type CredentialStatus = (typeof CREDENTIAL_STATUSES)[number];

export const credentialSchema = z.object({
  id: z.string(),
  user_id: z.string(),
  // A kind this client does not know keeps its text; it is shown as written.
  kind: z.string(),
  number: z.string().nullable().default(null),
  issuer: z.string().nullable().default(null),
  valid_until: z.string().nullable().default(null),
  // An unknown status reads as pending: the credential does not sign until someone confirms it.
  status: z.enum(CREDENTIAL_STATUSES).catch("pending"),
  confirmed_at: z.string().nullable().default(null),
  revoked_at: z.string().nullable().default(null),
  created_at: z.string(),
});

export type Credential = z.infer<typeof credentialSchema>;

export const credentialListSchema = z.object({
  credentials: z.array(credentialSchema),
});

export type CredentialList = z.infer<typeof credentialListSchema>;

export const EMPTY_CREDENTIAL_LIST: CredentialList = { credentials: [] };

export interface DeclareCredentialInput {
  kind: CredentialKind;
  number: string;
  issuer?: string;
  // A day, YYYY-MM-DD; absent when the credential has no end date.
  valid_until?: string;
}
