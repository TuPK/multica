"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@delegora/ui/components/ui/button";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@delegora/ui/components/ui/select";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
import { memberListOptions } from "@delegora/core/workspace/queries";
import {
  CREDENTIAL_KINDS,
  credentialsOptions,
  useConfirmCredential,
  useDeclareCredential,
  useRevokeCredential,
  type Credential,
  type CredentialKind,
} from "@delegora/core/packs/fork";
import { useT } from "../i18n";
import { SettingsCard, SettingsRow, SettingsSection } from "../settings/components/settings-layout";

const MAX_NUMBER = 64;

/**
 * The professional credentials of the workspace's members (profession packs). A member declares their own; an owner or
 * an admin confirms and revokes. A confirmed credential is what lets its holder complete work a squad signs off. Numbers
 * are visible to the holder and to owners and admins only; the server withholds them from everyone else.
 */
export function CredentialsSection() {
  const { t } = useT("settings");
  const wsId = useWorkspaceId();
  const { role, userId } = useCurrentMember(wsId);
  const { data } = useQuery(credentialsOptions(wsId));
  const { data: members = [] } = useQuery(memberListOptions(wsId));
  const declare = useDeclareCredential(wsId);
  const confirm = useConfirmCredential(wsId);
  const revoke = useRevokeCredential(wsId);

  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<CredentialKind>("tax_agent");
  const [number, setNumber] = useState("");
  const [issuer, setIssuer] = useState("");
  const [validUntil, setValidUntil] = useState("");

  const isReviewer = role === "owner" || role === "admin";
  const canDeclare = role === "owner" || role === "admin" || role === "member";
  const credentials = data?.credentials ?? [];
  const nameOf = (credential: Credential) =>
    credential.user_id === userId
      ? t(($) => $.credentials.you)
      : (members.find((m) => m.user_id === credential.user_id)?.name ?? credential.user_id);

  const kindLabel = (value: string) => {
    switch (value) {
      case "tax_agent":
        return t(($) => $.credentials.kinds.tax_agent);
      case "accountant":
        return t(($) => $.credentials.kinds.accountant);
      case "teacher":
        return t(($) => $.credentials.kinds.teacher);
      case "real_estate_broker":
        return t(($) => $.credentials.kinds.real_estate_broker);
      case "lawyer":
        return t(($) => $.credentials.kinds.lawyer);
      case "other":
        return t(($) => $.credentials.kinds.other);
      default:
        return value;
    }
  };

  const statusLabel = (value: Credential["status"]) => {
    switch (value) {
      case "confirmed":
        return t(($) => $.credentials.status.confirmed);
      case "expired":
        return t(($) => $.credentials.status.expired);
      case "revoked":
        return t(($) => $.credentials.status.revoked);
      default:
        return t(($) => $.credentials.status.pending);
    }
  };

  const reset = () => {
    setKind("tax_agent");
    setNumber("");
    setIssuer("");
    setValidUntil("");
    setOpen(false);
  };

  const submit = (event: React.FormEvent) => {
    event.preventDefault();
    const trimmed = number.trim();
    if (trimmed === "" || trimmed.length > MAX_NUMBER || declare.isPending) return;
    // The toast is attached to the promise, so it still shows when this section closes before the answer.
    void declare
      .mutateAsync({
        kind,
        number: trimmed,
        issuer: issuer.trim() || undefined,
        valid_until: validUntil || undefined,
      })
      .then(
        () => {
          toast.success(t(($) => $.credentials.declared_toast));
          reset();
        },
        () => toast.error(t(($) => $.credentials.save_failed)),
      );
  };

  const confirmOne = (id: string) => {
    void confirm.mutateAsync(id).then(
      () => toast.success(t(($) => $.credentials.confirmed_toast)),
      () => toast.error(t(($) => $.credentials.save_failed)),
    );
  };

  const revokeOne = (id: string) => {
    void revoke.mutateAsync(id).then(
      () => toast.success(t(($) => $.credentials.revoked_toast)),
      () => toast.error(t(($) => $.credentials.save_failed)),
    );
  };

  const kindItems = CREDENTIAL_KINDS.map((value) => ({ value, label: kindLabel(value) }));

  return (
    <SettingsSection
      title={t(($) => $.credentials.title)}
      anchor="credentials"
      action={
        canDeclare && !open ? (
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            {t(($) => $.credentials.declare)}
          </Button>
        ) : null
      }
    >
      <SettingsCard>
        {open ? (
          <form onSubmit={submit} className="space-y-4 p-4">
            <div className="space-y-1.5">
              <Label htmlFor="credential-kind">{t(($) => $.credentials.kind_label)}</Label>
              <Select items={kindItems} value={kind} onValueChange={(value) => setKind(value as CredentialKind)}>
                <SelectTrigger id="credential-kind" className="w-full">
                  <SelectValue>{() => kindLabel(kind)}</SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {kindItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="credential-number">{t(($) => $.credentials.number_label)}</Label>
              <Input
                id="credential-number"
                value={number}
                maxLength={MAX_NUMBER}
                onChange={(event) => setNumber(event.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="credential-issuer">{t(($) => $.credentials.issuer_label)}</Label>
              <Input id="credential-issuer" value={issuer} onChange={(event) => setIssuer(event.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="credential-valid-until">{t(($) => $.credentials.valid_until_label)}</Label>
              <Input
                id="credential-valid-until"
                type="date"
                value={validUntil}
                onChange={(event) => setValidUntil(event.target.value)}
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" size="sm" onClick={reset}>
                {t(($) => $.credentials.cancel)}
              </Button>
              <Button type="submit" size="sm" disabled={number.trim() === "" || declare.isPending}>
                {t(($) => $.credentials.save)}
              </Button>
            </div>
          </form>
        ) : null}
        {credentials.length === 0 ? (
          <p className="text-muted-foreground p-4 text-sm">{t(($) => $.credentials.empty)}</p>
        ) : (
          credentials.map((credential) => (
            <SettingsRow
              key={credential.id}
              label={
                <span className="flex flex-wrap items-center gap-2">
                  {kindLabel(credential.kind)}
                  <Badge variant="outline">{statusLabel(credential.status)}</Badge>
                </span>
              }
              description={
                <span>
                  {nameOf(credential)}
                  {" · "}
                  {credential.number !== null ? (
                    <>
                      {credential.number}
                      {credential.issuer ? ` · ${credential.issuer}` : ""}
                    </>
                  ) : (
                    t(($) => $.credentials.hidden)
                  )}
                  {credential.valid_until
                    ? ` · ${t(($) => $.credentials.valid_until_value, { day: credential.valid_until })}`
                    : ""}
                </span>
              }
            >
              {isReviewer ? (
                <div className="flex gap-2">
                  {credential.status === "pending" ? (
                    <Button size="sm" variant="outline" onClick={() => confirmOne(credential.id)}>
                      {t(($) => $.credentials.confirm)}
                    </Button>
                  ) : null}
                  {credential.status !== "revoked" ? (
                    <Button size="sm" variant="ghost" onClick={() => revokeOne(credential.id)}>
                      {t(($) => $.credentials.revoke)}
                    </Button>
                  ) : null}
                </div>
              ) : null}
            </SettingsRow>
          ))
        )}
      </SettingsCard>
    </SettingsSection>
  );
}
