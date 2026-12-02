import { useEffect, useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { TextInput } from "@astryxdesign/core/TextInput";
import { getApiErrorMessage, PlatformApiError } from "../api/client";
import {
  useCreateManagedAgent,
  useScheduleManagedAgentMetering,
  useUpdateManagedAgent,
} from "../api/hooks";
import type { ManagedAgent } from "../api/schemas";
import { t } from "../i18n";

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * Maps the stable managed-agent error codes to translated text. Any other error
 * keeps its server text, or the fallback when the server sent none.
 */
export function getManagedAgentErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof PlatformApiError) {
    switch (err.code) {
      case "managed_agent_api_unconfigured":
        return t("Managed agents are not configured on this server.");
      case "invalid_request":
        return t("Check the fields and try again.");
      case "invalid_runtime":
        return t("This runtime is not in the selected workspace.");
      case "runtime_offline":
        return t("The runtime is offline. Bring it online, then try again.");
      case "managed_agent_not_found":
        return t("This managed agent no longer exists.");
      case "forbidden":
        return t("Your staff role cannot change managed agents.");
      case "delegora_api_error":
        return t("Delegora could not complete the change. Try again.");
      case "pricing_exists":
        return t("A pricing row already starts at this date and time. Choose another effective date.");
      case "pricing_not_configured":
        return t("The pricing row is missing a value. Add a pricing row with every value set, then try again.");
      case "already_metered":
        return t("This agent already bills by metering.");
      case "usage_line_blocked":
        return t("The workspace billing currency or plan blocks this usage line.");
      case "period_closed":
        return t("This period is closed, so its figures can no longer change.");
      case "period_not_ended":
        return t("This period has not ended yet, so it cannot be closed.");
      case "notice_not_sent":
        return t("The notice to the customer could not be sent, so metering was not switched on. Try again.");
      default:
        break;
    }
  }
  return getApiErrorMessage(err, fallback);
}

/** A free task cap is a whole number of 0 or more. Returns the message for any other value. */
function freeTaskCapError(value: number | null): string | null {
  return value !== null && Number.isInteger(value) && value >= 0
    ? null
    : t("Free task cap must be a whole number of 0 or more.");
}

/** The field status that shows a validation message once the operator has tried to submit. */
export function errorStatus(message: string | null, showErrors: boolean) {
  return showErrors && message ? { type: "error" as const, message } : undefined;
}

export interface CreateManagedAgentDialogProps {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
}

/** Creates a managed agent. The dialog closes once the server accepts the row; a refusal keeps it open with the message. */
export function CreateManagedAgentDialog({ isOpen, onOpenChange }: CreateManagedAgentDialogProps) {
  const createAgent = useCreateManagedAgent();
  const [workspaceId, setWorkspaceId] = useState("");
  const [runtimeId, setRuntimeId] = useState("");
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const [freeTaskCap, setFreeTaskCap] = useState<number | null>(null);
  const [description, setDescription] = useState("");
  const [showErrors, setShowErrors] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!isOpen) return;
    setWorkspaceId("");
    setRuntimeId("");
    setName("");
    setModel("");
    setFreeTaskCap(null);
    setDescription("");
    setShowErrors(false);
    setError(null);
  }, [isOpen]);

  const errors = {
    workspaceId: UUID_PATTERN.test(workspaceId.trim()) ? null : t("Enter the workspace ID as a UUID."),
    runtimeId: UUID_PATTERN.test(runtimeId.trim()) ? null : t("Enter the runtime ID as a UUID."),
    name: name.trim() ? null : t("Name is required."),
    model: model.trim() ? null : t("Model is required."),
    freeTaskCap: freeTaskCapError(freeTaskCap),
  };
  const hasErrors = Object.values(errors).some((message) => message !== null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (createAgent.isPending) return;
    setShowErrors(true);
    if (hasErrors || freeTaskCap === null) return;
    setError(null);
    const trimmedDescription = description.trim();
    try {
      await createAgent.mutateAsync({
        workspace_id: workspaceId.trim(),
        runtime_id: runtimeId.trim(),
        name: name.trim(),
        model: model.trim(),
        free_task_cap: freeTaskCap,
        ...(trimmedDescription ? { description: trimmedDescription } : {}),
      });
      onOpenChange(false);
    } catch (err: unknown) {
      setError(getManagedAgentErrorMessage(err, t("Failed to create managed agent")));
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onOpenChange={(open) => !createAgent.isPending && onOpenChange(open)}
      purpose="form"
    >
      <form onSubmit={submit} className="space-y-4">
        <DialogHeader title={t("Create managed agent")} />

        <TextInput
          id="managed-agent-workspace-id"
          label={t("Workspace ID")}
          value={workspaceId}
          onChange={(value) => setWorkspaceId(value)}
          isRequired
          isDisabled={createAgent.isPending}
          status={errorStatus(errors.workspaceId, showErrors)}
          width="100%"
        />

        <TextInput
          id="managed-agent-runtime-id"
          label={t("Runtime ID")}
          value={runtimeId}
          onChange={(value) => setRuntimeId(value)}
          isRequired
          isDisabled={createAgent.isPending}
          status={errorStatus(errors.runtimeId, showErrors)}
          width="100%"
        />

        <TextInput
          id="managed-agent-name"
          label={t("Name")}
          value={name}
          onChange={(value) => setName(value)}
          isRequired
          isDisabled={createAgent.isPending}
          status={errorStatus(errors.name, showErrors)}
          width="100%"
        />

        <TextInput
          id="managed-agent-model"
          label={t("Model")}
          value={model}
          onChange={(value) => setModel(value)}
          isRequired
          isDisabled={createAgent.isPending}
          status={errorStatus(errors.model, showErrors)}
          width="100%"
        />

        <NumberInput
          id="managed-agent-create-free-task-cap"
          label={t("Free task cap")}
          isRequired
          isIntegerOnly
          value={freeTaskCap}
          onChange={(value) => setFreeTaskCap(value)}
          isDisabled={createAgent.isPending}
          status={errorStatus(errors.freeTaskCap, showErrors)}
          width="100%"
        />

        <TextInput
          id="managed-agent-description"
          label={t("Description (optional)")}
          value={description}
          onChange={(value) => setDescription(value)}
          isDisabled={createAgent.isPending}
          width="100%"
        />

        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            isDisabled={createAgent.isPending}
            label={t("Cancel")}
            variant="secondary"
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="submit"
            label={t("Create")}
            variant="primary"
            isLoading={createAgent.isPending}
            aria-busy={createAgent.isPending}
            isDisabled={createAgent.isPending}
          />
        </div>
      </form>
    </Dialog>
  );
}

export interface EditFreeTaskCapDialogProps {
  /** The agent to edit, or null while the dialog is closed. */
  agent: ManagedAgent | null;
  onOpenChange: (open: boolean) => void;
}

/**
 * Changes the free task cap of one agent. The screen keys this dialog by agent
 * id, so each opening starts from that agent's current cap.
 */
export function EditFreeTaskCapDialog({ agent, onOpenChange }: EditFreeTaskCapDialogProps) {
  const updateAgent = useUpdateManagedAgent();
  const [freeTaskCap, setFreeTaskCap] = useState<number | null>(agent?.free_task_cap ?? null);
  const [showErrors, setShowErrors] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const capError = freeTaskCapError(freeTaskCap);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!agent || updateAgent.isPending) return;
    setShowErrors(true);
    if (capError || freeTaskCap === null) return;
    setError(null);
    try {
      await updateAgent.mutateAsync({ agentId: agent.agent_id, free_task_cap: freeTaskCap });
      onOpenChange(false);
    } catch (err: unknown) {
      setError(getManagedAgentErrorMessage(err, t("Failed to update the free task cap")));
    }
  };

  return (
    <Dialog
      isOpen={agent !== null}
      onOpenChange={(open) => !updateAgent.isPending && onOpenChange(open)}
      purpose="form"
    >
      <form onSubmit={submit} className="space-y-4">
        <DialogHeader
          title={t("Edit free task cap")}
          subtitle={agent?.workspace_name || undefined}
        />

        <NumberInput
          id="managed-agent-free-task-cap"
          label={t("Free task cap")}
          isRequired
          isIntegerOnly
          value={freeTaskCap}
          onChange={(value) => setFreeTaskCap(value)}
          isDisabled={updateAgent.isPending}
          status={errorStatus(capError, showErrors)}
          width="100%"
        />

        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            isDisabled={updateAgent.isPending}
            label={t("Cancel")}
            variant="secondary"
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="submit"
            label={t("Save")}
            variant="primary"
            isLoading={updateAgent.isPending}
            aria-busy={updateAgent.isPending}
            isDisabled={updateAgent.isPending}
          />
        </div>
      </form>
    </Dialog>
  );
}

export interface SwitchToMeteringDialogProps {
  /** The free agent to switch, or null while the dialog is closed. */
  agent: ManagedAgent | null;
  onOpenChange: (open: boolean) => void;
  /** Called with the row the server answered with, which carries the date metering starts. */
  onSwitched: (agent: ManagedAgent) => void;
}

/**
 * Confirms the switch of a free agent to metering. The screen keys this dialog by
 * agent id. A refusal keeps the dialog open with the message.
 */
export function SwitchToMeteringDialog({ agent, onOpenChange, onSwitched }: SwitchToMeteringDialogProps) {
  const schedule = useScheduleManagedAgentMetering();
  const [error, setError] = useState<string | null>(null);

  const confirm = async () => {
    if (!agent || schedule.isPending) return;
    setError(null);
    try {
      const updated = await schedule.mutateAsync({ agentId: agent.agent_id });
      onSwitched(updated);
      onOpenChange(false);
    } catch (err: unknown) {
      setError(getManagedAgentErrorMessage(err, t("Failed to switch to metering")));
    }
  };

  return (
    <Dialog
      isOpen={agent !== null}
      onOpenChange={(open) => !schedule.isPending && onOpenChange(open)}
      purpose="info"
    >
      <div className="flex flex-col gap-4">
        <DialogHeader
          title={t("Switch {0} to metering", agent?.workspace_name || agent?.workspace_id || "")}
          subtitle={t("The switch takes effect after the notice period. The customer is emailed once.")}
        />

        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            isDisabled={schedule.isPending}
            label={t("Cancel")}
            variant="secondary"
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="button"
            label={t("Switch to metering")}
            variant="primary"
            isLoading={schedule.isPending}
            aria-busy={schedule.isPending}
            isDisabled={schedule.isPending}
            onClick={() => void confirm()}
          />
        </div>
      </div>
    </Dialog>
  );
}
