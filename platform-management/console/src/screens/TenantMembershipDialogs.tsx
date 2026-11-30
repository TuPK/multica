import { useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Selector } from "@astryxdesign/core/Selector";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Text } from "@astryxdesign/core/Text";
import { ConfirmReasonDialog } from "../components/ConfirmReasonDialog";
import { getApiErrorMessage, PlatformApiError } from "../api/client";
import {
  useAddTenantUser,
  useAddTenantWorkspace,
  useBulkTenantStatus,
  useMoveTenantWorkspace,
  useRemoveTenantWorkspace,
  useTenants,
  useTenantUsers,
  useUsers,
  useWorkspaces } from "../api/hooks";
import type { TenantBulkResult } from "../api/schemas";
import { t } from "../i18n";

/** The 409 answer that names the tenant an item belongs to now. */
function otherTenantOf(err: unknown): { code: string; tenantName: string } | null {
  if (!(err instanceof PlatformApiError) || err.status !== 409) return null;
  if (err.code !== "workspace_in_other_tenant" && err.code !== "user_in_other_tenant") return null;
  const name = err.details.tenant_name;
  return { code: err.code, tenantName: typeof name === "string" && name ? name : "-" };
}

/** The reason an item of a bulk change was not applied, read when shown so the language is current. */
function bulkSkipReason(code: string | null): string {
  switch (code) {
    case "not_in_tenant":
      return t("Not in this tenant");
    case "account_locked":
      return t("Account is pending deletion or deleted");
    case "self_target":
      return t("Your own account cannot be changed here");
    case "user_is_staff":
      return t("Staff members cannot be changed here");
    case "not_found":
      return t("Not found");
    default:
      return t("Not applied");
  }
}

interface ConfirmActionDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  confirmLabel: string;
  isPending: boolean;
  error: string | null;
  onConfirm: () => void;
  children?: React.ReactNode;
}

/** A confirmation for a move or removal, which takes no reason. */
function ConfirmActionDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  isPending,
  error,
  onConfirm,
  children }: ConfirmActionDialogProps) {
  return (
    <Dialog isOpen={open} onOpenChange={(next) => { if (!isPending) onOpenChange(next); }} purpose="form">
      <div className="flex flex-col gap-4">
        <DialogHeader title={title} subtitle={description} />
        {error && <Banner status="error" role="alert" title={error} />}
        {children}
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="secondary"
            isDisabled={isPending}
            label={t("Cancel")}
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="button"
            variant="destructive"
            label={confirmLabel}
            isLoading={isPending}
            isDisabled={isPending}
            onClick={onConfirm}
          />
        </div>
      </div>
    </Dialog>
  );
}

interface TenantMembershipProps {
  tenantId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** Link a workspace to this tenant. A workspace of another tenant needs a confirmed move. */
export function AddWorkspaceDialog({ tenantId, open, onOpenChange }: TenantMembershipProps) {
  const [search, setSearch] = useState("");
  const [workspaceId, setWorkspaceId] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [moveFrom, setMoveFrom] = useState<string | null>(null);
  const workspaces = useWorkspaces({ q: search.trim() || undefined });
  const add = useAddTenantWorkspace();
  const rows = workspaces.data ?? [];
  const selected = rows.find((ws) => ws.id === workspaceId);

  const submit = async (confirmMove: boolean) => {
    if (!workspaceId) return;
    setError(null);
    try {
      await add.mutateAsync({ tenantId, workspaceId, confirmMove });
      onOpenChange(false);
    } catch (err) {
      const other = otherTenantOf(err);
      if (other) {
        setMoveFrom(other.tenantName);
        return;
      }
      setError(getApiErrorMessage(err, t("Failed to add the workspace")));
    }
  };

  return (
    <Dialog
      isOpen={open}
      onOpenChange={(next) => {
        if (add.isPending) return;
        if (!next) {
          setError(null);
          setMoveFrom(null);
          setWorkspaceId("");
        }
        onOpenChange(next);
      }}
      purpose="form"
    >
      <div className="flex flex-col gap-4">
        <DialogHeader title={t("Add workspace")} subtitle={t("Pick a workspace to link to this tenant.")} />
        {error && <Banner status="error" role="alert" title={error} />}
        {moveFrom && (
          <Banner
            status="warning"
            role="alert"
            title={t("This workspace belongs to {0}. Moving it here removes it from that tenant.", moveFrom)}
          />
        )}
        <TextInput
          type="search"
          label={t("Search workspaces")}
          width="100%"
          value={search}
          onChange={(value) => {
            setSearch(value);
            setWorkspaceId("");
            setMoveFrom(null);
          }}
        />
        <Selector
          label={t("Workspace")}
          width="100%"
          options={rows.map((ws) => ({
            value: ws.id,
            label: ws.tenant_id && ws.tenant_id !== tenantId
              ? `${ws.name || ws.slug} (${ws.tenant_name || ws.tenant_id})`
              : ws.name || ws.slug }))}
          value={workspaceId}
          onChange={(val) => {
            setWorkspaceId(val ?? "");
            setMoveFrom(null);
          }}
        />
        {selected && selected.tenant_id === tenantId && (
          <Text type="supporting">{t("This workspace is already in this tenant.")}</Text>
        )}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="secondary" isDisabled={add.isPending} label={t("Cancel")} onClick={() => onOpenChange(false)} />
          <Button
            type="button"
            variant="primary"
            label={moveFrom ? t("Confirm move") : t("Add workspace")}
            isLoading={add.isPending}
            isDisabled={!workspaceId || add.isPending || selected?.tenant_id === tenantId}
            onClick={() => void submit(Boolean(moveFrom))}
          />
        </div>
      </div>
    </Dialog>
  );
}

interface MoveWorkspaceProps extends TenantMembershipProps {
  workspaceId: string;
  workspaceName: string;
}

/** Move a workspace from this tenant to another tenant. */
export function MoveWorkspaceDialog({ tenantId, workspaceId, workspaceName, open, onOpenChange }: MoveWorkspaceProps) {
  const [search, setSearch] = useState("");
  const [target, setTarget] = useState("");
  const [error, setError] = useState<string | null>(null);
  const tenants = useTenants({ q: search.trim() || undefined });
  const move = useMoveTenantWorkspace();
  const options = (tenants.data ?? []).filter((tn) => tn.id !== tenantId);

  return (
    <ConfirmActionDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setError(null);
          setTarget("");
          setSearch("");
        }
        onOpenChange(next);
      }}
      title={t("Move workspace")}
      description={t("Move {0} to another tenant. It leaves this tenant at once.", workspaceName)}
      confirmLabel={t("Move workspace")}
      isPending={move.isPending}
      error={error}
      onConfirm={() => {
        if (!target) return;
        setError(null);
        move
          .mutateAsync({ tenantId, workspaceId, targetTenantId: target })
          .then(
            () => onOpenChange(false),
            (err: unknown) => setError(getApiErrorMessage(err, t("Failed to move the workspace"))),
          );
      }}
    >
      <TextInput
        type="search"
        label={t("Search tenants")}
        width="100%"
        value={search}
        onChange={(value) => setSearch(value)}
      />
      <Selector
        label={t("Target tenant")}
        width="100%"
        options={options.map((tn) => ({ value: tn.id, label: tn.name || tn.id }))}
        value={target}
        onChange={(val) => setTarget(val ?? "")}
      />
    </ConfirmActionDialog>
  );
}

interface RemoveWorkspaceProps extends TenantMembershipProps {
  workspaceId: string;
  workspaceName: string;
}

/** Unlink a workspace from this tenant. The workspace keeps its data and members. */
export function RemoveWorkspaceDialog({ tenantId, workspaceId, workspaceName, open, onOpenChange }: RemoveWorkspaceProps) {
  const [error, setError] = useState<string | null>(null);
  const remove = useRemoveTenantWorkspace();
  return (
    <ConfirmActionDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) setError(null);
        onOpenChange(next);
      }}
      title={t("Remove workspace from tenant")}
      description={t("{0} leaves this tenant. It is not deleted.", workspaceName)}
      confirmLabel={t("Remove from tenant")}
      isPending={remove.isPending}
      error={error}
      onConfirm={() => {
        setError(null);
        remove
          .mutateAsync({ tenantId, workspaceId })
          .then(
            () => onOpenChange(false),
            (err: unknown) => setError(getApiErrorMessage(err, t("Failed to remove the workspace"))),
          );
      }}
    />
  );
}

/** Add a user to this tenant. A user of another tenant needs a confirmed move. */
export function AddUserDialog({ tenantId, open, onOpenChange }: TenantMembershipProps) {
  const [search, setSearch] = useState("");
  const [userId, setUserId] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [moveFrom, setMoveFrom] = useState<string | null>(null);
  const users = useUsers({ q: search.trim() || undefined });
  const add = useAddTenantUser();

  const submit = async (confirmMove: boolean) => {
    if (!userId) return;
    setError(null);
    try {
      await add.mutateAsync({ tenantId, userId, confirmMove });
      onOpenChange(false);
    } catch (err) {
      const other = otherTenantOf(err);
      if (other) {
        setMoveFrom(other.tenantName);
        return;
      }
      setError(getApiErrorMessage(err, t("Failed to add the user")));
    }
  };

  return (
    <Dialog
      isOpen={open}
      onOpenChange={(next) => {
        if (add.isPending) return;
        if (!next) {
          setError(null);
          setMoveFrom(null);
          setUserId("");
        }
        onOpenChange(next);
      }}
      purpose="form"
    >
      <div className="flex flex-col gap-4">
        <DialogHeader title={t("Add user")} subtitle={t("The user joins the tenant's first workspace as a member.")} />
        {error && <Banner status="error" role="alert" title={error} />}
        {moveFrom && (
          <Banner
            status="warning"
            role="alert"
            title={t("This user belongs to {0}. Moving it here removes its memberships in that tenant.", moveFrom)}
          />
        )}
        <TextInput
          type="search"
          label={t("Search users")}
          width="100%"
          value={search}
          onChange={(value) => {
            setSearch(value);
            setUserId("");
            setMoveFrom(null);
          }}
        />
        <Selector
          label={t("User")}
          width="100%"
          options={(users.data ?? []).map((u) => ({ value: u.id, label: u.email || u.name || u.id }))}
          value={userId}
          onChange={(val) => {
            setUserId(val ?? "");
            setMoveFrom(null);
          }}
        />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="secondary" isDisabled={add.isPending} label={t("Cancel")} onClick={() => onOpenChange(false)} />
          <Button
            type="button"
            variant="primary"
            label={moveFrom ? t("Confirm move") : t("Add user")}
            isLoading={add.isPending}
            isDisabled={!userId || add.isPending}
            onClick={() => void submit(Boolean(moveFrom))}
          />
        </div>
      </div>
    </Dialog>
  );
}

export interface BulkItem {
  id: string;
  label: string;
}

interface BulkStatusProps extends TenantMembershipProps {
  target: "workspaces" | "users";
  items: BulkItem[];
}

/**
 * Suspend or reactivate several workspaces, or users, of this tenant. Each item
 * is applied or skipped on its own; the result lists what was skipped and why.
 */
export function BulkStatusDialog({ tenantId, target, items, open, onOpenChange }: BulkStatusProps) {
  const [picked, setPicked] = useState<Record<string, boolean>>({});
  const [status, setStatus] = useState<"suspended" | "active">("suspended");
  const [error, setError] = useState<string | null>(null);
  const [results, setResults] = useState<TenantBulkResult[] | null>(null);
  const bulk = useBulkTenantStatus();
  const ids = items.filter((it) => picked[it.id]).map((it) => it.id);
  const labelOf = (id: string) => items.find((it) => it.id === id)?.label ?? id;

  const reset = () => {
    setPicked({});
    setError(null);
    setResults(null);
  };

  const summary = results
    ? {
        changed: results.filter((r) => r.ok && r.changed).length,
        skipped: results.filter((r) => !r.ok) }
    : null;

  return (
    <ConfirmReasonDialog
      open={open}
      onOpenChange={(next) => {
        if (bulk.isPending) return;
        if (!next) reset();
        onOpenChange(next);
      }}
      title={target === "workspaces" ? t("Change workspace status") : t("Change user status")}
      description={t("Applies to the selected items only.")}
      confirmLabel={status === "suspended" ? t("Suspend selected") : t("Reactivate selected")}
      confirmVariant="destructive"
      isPending={bulk.isPending}
      error={error}
      onConfirm={async (reason) => {
        if (ids.length === 0) {
          setError(t("Select at least one item."));
          return;
        }
        setError(null);
        try {
          const res = await bulk.mutateAsync({ tenantId, target, ids, status, reason });
          setResults(res.results);
        } catch (err) {
          setError(getApiErrorMessage(err, t("Failed to change the status")));
        }
      }}
    >
      {results === null && (
        <>
          <Selector
            label={t("New status")}
            width="100%"
            options={[
              { value: "suspended", label: t("Suspended") },
              { value: "active", label: t("Active") },
            ]}
            value={status}
            onChange={(val) => setStatus(val === "active" ? "active" : "suspended")}
          />
          <div className="flex flex-col gap-2">
            {items.length === 0 && <Text type="supporting">{t("Nothing to select.")}</Text>}
            {items.map((it) => (
              <CheckboxInput
                key={it.id}
                id={`bulk-${target}-${it.id}`}
                label={it.label}
                value={Boolean(picked[it.id])}
                onChange={(checked) => setPicked((prev) => ({ ...prev, [it.id]: checked }))}
                isDisabled={bulk.isPending}
              />
            ))}
          </div>
        </>
      )}
      {summary && (
        <div className="flex flex-col gap-2">
          <Banner
            status={summary.skipped.length > 0 ? "warning" : "success"}
            role="status"
            title={t("{0} updated, {1} skipped.", summary.changed, summary.skipped.length)}
          />
          {summary.skipped.map((r) => (
            <Text key={r.id} type="supporting">
              {`${labelOf(r.id)}: ${bulkSkipReason(r.code)}`}
            </Text>
          ))}
        </div>
      )}
    </ConfirmReasonDialog>
  );
}

/** Suspend or reactivate users of the tenant; the items are its users, first page. */
export function BulkUserStatusDialog({ tenantId, open, onOpenChange }: TenantMembershipProps) {
  const users = useTenantUsers(tenantId);
  const items = (users.data ?? []).map((u) => ({ id: u.user_id, label: u.email || u.name || u.user_id }));
  return <BulkStatusDialog tenantId={tenantId} target="users" items={items} open={open} onOpenChange={onOpenChange} />;
}
