import { useState } from "react";
import { Badge, type BadgeVariant } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Bot, Plus } from "@delegora/ui/icons";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { PageHeader } from "../components/PageHeader";
import { RowActions } from "../components/RowActions";
import { StatusBadge } from "../components/StatusBadge";
import {
  useManagedAgents,
  usePauseManagedAgent,
  useResumeManagedAgent,
} from "../api/hooks";
import type { ManagedAgent, ManagedAgentBillingMode } from "../api/schemas";
import { t } from "../i18n";
import { DATA_TABLE_CARD_CLASS } from "../components/tableLayout";
import {
  CreateManagedAgentDialog,
  EditFreeTaskCapDialog,
  getManagedAgentErrorMessage,
  SwitchToMeteringDialog,
} from "./ManagedAgentDialogs";

const BILLING_MODE_BADGES: Record<ManagedAgentBillingMode, { label: string; variant: BadgeVariant }> = {
  free: { label: "Free", variant: "neutral" },
  metered: { label: "Metered", variant: "info" },
  unknown: { label: "Unknown", variant: "neutral" },
};

function BillingModeBadge({ mode }: { mode: ManagedAgentBillingMode }) {
  const config = BILLING_MODE_BADGES[mode];
  return <Badge variant={config.variant} label={t(config.label)} />;
}

function IdCell({ id }: { id: string }) {
  return (
    <div className="max-w-44 truncate font-mono text-caption text-muted-foreground" title={id}>
      {id || "-"}
    </div>
  );
}

export function ManagedAgents() {
  const { data: agents = [], isLoading, isError, error, refetch } = useManagedAgents();
  const pauseAgent = usePauseManagedAgent();
  const resumeAgent = useResumeManagedAgent();

  const [createOpen, setCreateOpen] = useState(false);
  // The cap dialog is keyed by agent id in the render below, so it starts from the agent it opens for.
  const [capAgent, setCapAgent] = useState<ManagedAgent | null>(null);
  // Same keyed-dialog approach for the switch to metering.
  const [meteringAgent, setMeteringAgent] = useState<ManagedAgent | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const toggleAgent = async (agent: ManagedAgent) => {
    if (pauseAgent.isPending || resumeAgent.isPending) return;
    setActionError(null);
    try {
      if (agent.status === "active") {
        await pauseAgent.mutateAsync({ agentId: agent.agent_id });
      } else if (agent.status === "paused") {
        await resumeAgent.mutateAsync({ agentId: agent.agent_id });
      }
    } catch (err: unknown) {
      setActionError(getManagedAgentErrorMessage(err, t("Failed to update the managed agent")));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Managed agents")}
        meta={!isLoading && !isError ? t("{0} shown", agents.length.toLocaleString()) : undefined}
        actions={
          <Button
            label={t("Create managed agent")}
            variant="primary"
            size="sm"
            icon={<Plus className="size-4" aria-hidden="true" />}
            onClick={() => setCreateOpen(true)}
          />
        }
      />

      {actionError && <Banner status="error" role="alert" title={actionError} />}

      {notice && <Banner status="info" role="status" title={notice} />}

      {isLoading && <LoadingState message={t("Loading managed agents...")} />}

      {isError && (
        <ErrorState
          title={t("Failed to load managed agents")}
          message={error instanceof Error ? error.message : undefined}
          onRetry={refetch}
        />
      )}

      {!isLoading && !isError && agents.length === 0 && (
        <EmptyState
          icon={<Bot className="size-5" aria-hidden="true" />}
          title={t("No managed agents")}
          description={t("Create one to run an agent in a customer workspace on one of its runtimes.")}
          actions={
            <Button
              label={t("Create managed agent")}
              variant="secondary"
              size="sm"
              onClick={() => setCreateOpen(true)}
            />
          }
        />
      )}

      {!isLoading && !isError && agents.length > 0 && (
        <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
          <Table density="balanced" dividers="rows" hasHover>
            <TableHeader>
              <TableRow isHeaderRow>
                <TableHeaderCell className="min-w-48">{t("Workspace")}</TableHeaderCell>
                <TableHeaderCell className="min-w-36">{t("Agent ID")}</TableHeaderCell>
                <TableHeaderCell className="min-w-36">{t("Runtime ID")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28">{t("Billing mode")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28">{t("Status")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28 text-right">{t("Free task cap")}</TableHeaderCell>
                <TableHeaderCell className="min-w-44">{t("Metered from")}</TableHeaderCell>
                <TableHeaderCell className="min-w-20 text-right">{t("Action")}</TableHeaderCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {agents.map((agent: ManagedAgent) => {
                const workspaceLabel = agent.workspace_name || agent.workspace_id;
                const toggleLabel = agent.status === "paused" ? t("Resume") : t("Pause");
                return (
                  <TableRow key={agent.agent_id}>
                    <TableCell>
                      <div className="max-w-52 truncate font-medium text-foreground" title={workspaceLabel}>
                        {workspaceLabel}
                      </div>
                      <IdCell id={agent.workspace_id} />
                    </TableCell>
                    <TableCell>
                      <IdCell id={agent.agent_id} />
                    </TableCell>
                    <TableCell>
                      <IdCell id={agent.runtime_id} />
                    </TableCell>
                    <TableCell>
                      <BillingModeBadge mode={agent.billing_mode} />
                    </TableCell>
                    <TableCell>
                      <StatusBadge status={agent.status} />
                    </TableCell>
                    <TableCell className="text-right">
                      <Text type="body" hasTabularNumbers className="whitespace-nowrap">
                        {agent.free_task_cap.toLocaleString()}
                      </Text>
                    </TableCell>
                    <TableCell>
                      <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
                        {agent.metered_from ? new Date(agent.metered_from).toLocaleString() : "-"}
                      </Text>
                    </TableCell>
                    <TableCell className="text-right">
                      <RowActions
                        label={t("managed agent {0}", workspaceLabel)}
                        actions={[
                          ...(agent.status === "active" || agent.status === "paused"
                            ? [
                                {
                                  label: toggleLabel,
                                  busy: pauseAgent.isPending || resumeAgent.isPending,
                                  onSelect: () => void toggleAgent(agent),
                                },
                              ]
                            : []),
                          ...(agent.billing_mode === "free"
                            ? [{ label: t("Switch to metering"), onSelect: () => setMeteringAgent(agent) }]
                            : []),
                          { label: t("Edit free task cap"), onSelect: () => setCapAgent(agent) },
                        ]}
                      />
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </Card>
      )}

      <CreateManagedAgentDialog isOpen={createOpen} onOpenChange={setCreateOpen} />

      <EditFreeTaskCapDialog
        key={capAgent?.agent_id ?? "closed"}
        agent={capAgent}
        onOpenChange={(open) => {
          if (!open) setCapAgent(null);
        }}
      />

      <SwitchToMeteringDialog
        key={meteringAgent?.agent_id ?? "closed"}
        agent={meteringAgent}
        onOpenChange={(open) => {
          if (!open) setMeteringAgent(null);
        }}
        onSwitched={(updated) => {
          setActionError(null);
          const name = updated.workspace_name || updated.workspace_id;
          setNotice(
            updated.metered_from
              ? t("Metering starts {0} for {1}.", new Date(updated.metered_from).toLocaleString(), name)
              : t("Metering switch requested for {0}.", name),
          );
        }}
      />
    </div>
  );
}
