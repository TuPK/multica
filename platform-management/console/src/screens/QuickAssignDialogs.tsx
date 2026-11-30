import { useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Selector } from "@astryxdesign/core/Selector";
import { getApiErrorMessage } from "../api/client";
import {
  useAddWorkspaceMember,
  useAssignUserToTenant,
  useAssignWorkspaceToTenant,
  useTenants,
  useUser,
  useWorkspaces,
} from "../api/hooks";
import {
  isTenantConflict,
  quickAssignStep,
  type QuickAssignStep,
  type TenantConflictCode,
} from "../api/quick-assign";
import { t } from "../i18n";

interface QuickAssignTarget {
  id: string;
  name: string;
}

interface QuickAssignDialogProps {
  title: string;
  subtitle: string;
  targetLabel: string;
  assignLabel: string;
  noTargetsMessage: string;
  targets: QuickAssignTarget[];
  isLoadingTargets: boolean;
  // The step for a chosen target, from what the row already knows.
  stepFor: (targetId: string) => QuickAssignStep;
  // A 409 with this code, on a plain assignment, switches to the move warning.
  conflictCode?: TenantConflictCode;
  describeMove?: (targetName: string) => string;
  describeAlready: (targetName: string) => string;
  failureMessage: string;
  isPending: boolean;
  onAssign: (targetId: string, confirmMove: boolean) => Promise<void>;
  onClose: () => void;
}

// Pick a target and assign the subject to it. The warning step appears when the
// subject already belongs to another tenant; only its confirmation sends
// confirm_move true.
function QuickAssignDialog({
  title,
  subtitle,
  targetLabel,
  assignLabel,
  noTargetsMessage,
  targets,
  isLoadingTargets,
  stepFor,
  conflictCode,
  describeMove,
  describeAlready,
  failureMessage,
  isPending,
  onAssign,
  onClose,
}: QuickAssignDialogProps) {
  const [chosenId, setChosenId] = useState("");
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const targetId = targets.some((target) => target.id === chosenId) ? chosenId : (targets[0]?.id ?? "");
  const targetName = targets.find((target) => target.id === targetId)?.name ?? targetId;
  const knownStep = targetId ? stepFor(targetId) : "assign";
  const step: QuickAssignStep = knownStep === "assign" && conflict ? "move" : knownStep;
  const canSubmit = targetId !== "" && step !== "already" && !isPending;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canSubmit) return;
    setError(null);
    try {
      await onAssign(targetId, step === "move");
      onClose();
    } catch (err: unknown) {
      if (step === "assign" && conflictCode && isTenantConflict(err, conflictCode)) {
        setConflict(true);
        return;
      }
      setError(getApiErrorMessage(err, failureMessage));
    }
  };

  return (
    <Dialog isOpen onOpenChange={(open) => !open && !isPending && onClose()} purpose="form">
      <form onSubmit={handleSubmit} className="flex flex-col gap-4">
        <DialogHeader title={title} subtitle={subtitle} />

        {!isLoadingTargets && targets.length === 0 ? (
          <Banner status="info" title={noTargetsMessage} />
        ) : (
          <Selector
            label={targetLabel}
            width="100%"
            options={targets.map((target) => ({ value: target.id, label: target.name }))}
            value={targetId}
            isDisabled={isPending || isLoadingTargets}
            onChange={(value) => {
              if (!value) return;
              setChosenId(value);
              setConflict(false);
              setError(null);
            }}
          />
        )}

        {step === "move" && describeMove && <Banner status="warning" title={describeMove(targetName)} />}
        {step === "already" && <Banner status="info" title={describeAlready(targetName)} />}
        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="secondary"
            label={t("Cancel")}
            isDisabled={isPending}
            onClick={onClose}
          />
          <Button
            type="submit"
            variant="primary"
            label={step === "move" ? t("Move") : assignLabel}
            isDisabled={!canSubmit}
            isLoading={isPending}
            aria-busy={isPending || undefined}
          />
        </div>
      </form>
    </Dialog>
  );
}

interface QuickAssignUserTenantDialogProps {
  userId: string;
  email: string;
  onClose: () => void;
}

// The user list does not carry the tenant, so the user detail supplies it when
// loaded; otherwise the API's 409 decides, and the warning step follows it.
export function QuickAssignUserTenantDialog({ userId, email, onClose }: QuickAssignUserTenantDialogProps) {
  const user = useUser(userId);
  const tenants = useTenants({});
  const assignUser = useAssignUserToTenant();
  const currentTenantId = user.data?.tenant_id ?? null;

  return (
    <QuickAssignDialog
      title={t("Quick assign to tenant")}
      subtitle={email}
      targetLabel={t("Tenant")}
      assignLabel={t("Assign")}
      noTargetsMessage={t("No tenants are available.")}
      targets={(tenants.data ?? []).map((tenant) => ({ id: tenant.id, name: tenant.name || tenant.id }))}
      isLoadingTargets={tenants.isLoading}
      stepFor={(targetId) => quickAssignStep(currentTenantId, targetId)}
      conflictCode="user_in_other_tenant"
      describeMove={(targetName) => t("This user already belongs to another tenant. Move them to {0}?", targetName)}
      describeAlready={(targetName) => t("This user already belongs to {0}.", targetName)}
      failureMessage={t("Failed to assign user to tenant")}
      isPending={assignUser.isPending}
      onAssign={(tenantId, confirmMove) =>
        assignUser.mutateAsync({ tenantId, userId, confirmMove }).then(() => undefined)
      }
      onClose={onClose}
    />
  );
}

interface QuickAssignUserWorkspaceDialogProps {
  userId: string;
  email: string;
  onClose: () => void;
}

// A user can be a member of many workspaces, so this adds a membership (the
// workspace's "Add member" request) and never moves the user.
export function QuickAssignUserWorkspaceDialog({ userId, email, onClose }: QuickAssignUserWorkspaceDialogProps) {
  const user = useUser(userId);
  const workspaces = useWorkspaces({});
  const addMember = useAddWorkspaceMember();
  const memberWorkspaceIds = new Set((user.data?.memberships ?? []).map((membership) => membership.workspace_id));

  return (
    <QuickAssignDialog
      title={t("Quick assign to workspace")}
      subtitle={email}
      targetLabel={t("Workspace")}
      assignLabel={t("Assign")}
      noTargetsMessage={t("No workspaces are available.")}
      targets={(workspaces.data ?? []).map((workspace) => ({
        id: workspace.id,
        name: workspace.name || workspace.slug || workspace.id,
      }))}
      isLoadingTargets={workspaces.isLoading}
      stepFor={(workspaceId) => (memberWorkspaceIds.has(workspaceId) ? "already" : "assign")}
      describeAlready={(targetName) => t("This user is already a member of {0}.", targetName)}
      failureMessage={t("Failed to assign user to workspace")}
      isPending={addMember.isPending}
      onAssign={(workspaceId) =>
        addMember.mutateAsync({ workspaceId, email, role: "member" }).then(() => undefined)
      }
      onClose={onClose}
    />
  );
}

interface QuickAssignWorkspaceTenantDialogProps {
  workspaceId: string;
  workspaceName: string;
  currentTenantId: string;
  currentTenantName: string;
  onClose: () => void;
}

export function QuickAssignWorkspaceTenantDialog({
  workspaceId,
  workspaceName,
  currentTenantId,
  currentTenantName,
  onClose,
}: QuickAssignWorkspaceTenantDialogProps) {
  const tenants = useTenants({});
  const assignWorkspace = useAssignWorkspaceToTenant();

  return (
    <QuickAssignDialog
      title={t("Quick assign to tenant")}
      subtitle={workspaceName}
      targetLabel={t("Tenant")}
      assignLabel={t("Assign")}
      noTargetsMessage={t("No tenants are available.")}
      targets={(tenants.data ?? []).map((tenant) => ({ id: tenant.id, name: tenant.name || tenant.id }))}
      isLoadingTargets={tenants.isLoading}
      stepFor={(targetId) => quickAssignStep(currentTenantId, targetId)}
      conflictCode="workspace_in_other_tenant"
      describeMove={(targetName) =>
        t("This workspace already belongs to {0}. Move it to {1}?", currentTenantName, targetName)
      }
      describeAlready={(targetName) => t("This workspace already belongs to {0}.", targetName)}
      failureMessage={t("Failed to assign workspace to tenant")}
      isPending={assignWorkspace.isPending}
      onAssign={(tenantId, confirmMove) =>
        assignWorkspace.mutateAsync({ tenantId, workspaceId, confirmMove }).then(() => undefined)
      }
      onClose={onClose}
    />
  );
}
