import { useState } from "react";
import { Badge } from "@astryxdesign/core/Badge";
import { Card } from "@astryxdesign/core/Card";
import { Heading } from "@astryxdesign/core/Heading";
import { ProgressBar } from "@astryxdesign/core/ProgressBar";
import { RadioList, RadioListItem } from "@astryxdesign/core/RadioList";
import { Section } from "@astryxdesign/core/Section";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Button } from "@astryxdesign/core/Button";
import { Banner } from "@astryxdesign/core/Banner";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Selector } from "@astryxdesign/core/Selector";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { TabList, Tab } from "@astryxdesign/core/TabList";
import {
  Building2,
  Gauge,
  SlidersHorizontal } from "@delegora/ui/icons";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { LoadingState } from "../components/LoadingState";
import { ErrorState } from "../components/ErrorState";
import { EmptyState } from "../components/EmptyState";
import { MetadataList, MetadataListItem } from "../components/MetadataList";
import { getLimitOverrideErrorMessage } from "../api/client";
import {
  useLegalHolds,
  useMe,
  useSetTenantLimitCap,
  useSetTenantLimitOverride,
  useTenant,
  useTenantLimitCaps,
  useTenantResources } from "../api/hooks";
import {
  LIMIT_GATES,
  TENANT_GRANT_GATES,
  type ResourceUsageItem,
  type TenantGrantGate,
  type TenantWorkspace } from "../api/schemas";
import { TrialCell } from "../components/TrialCell";
import type { StaffRole } from "../components/types";
import {
  computeResourcePercent,
  formatResourceAmount,
  formatResourceLimit,
  resolveResourceState,
  ResourceStateBadge,
  resourceTypeLabel } from "./Resources";
import { formatBytes, maxWorkspacesLabel, statusSummaryText } from "./Tenants";
import { TenantPolicy } from "./TenantPolicy";
import { WorkspaceAccountMenu } from "./WorkspaceAccountMenu";
import { TenantUsers } from "./TenantUsers";
import {
  AddUserDialog,
  AddWorkspaceDialog,
  BulkStatusDialog,
  BulkUserStatusDialog,
  MoveWorkspaceDialog,
  RemoveWorkspaceDialog } from "./TenantMembershipDialogs";
import { t } from "../i18n";
import { DATA_TABLE_CARD_CLASS } from "../components/tableLayout";

interface TenantDetailProps {
  tenantId: string;
  onBack: () => void;
  onSelectWorkspace: (id: string) => void;
  onSelectUser?: (userId: string) => void;
  userRole?: StaffRole;
}

/**
 * The usage cell text of a workspace. A workspace with no daily row has a null
 * (or missing) usage day and shows "-", not zeros.
 */
function usageSummary(workspace: TenantWorkspace): string {
  if (!workspace.usage_day) return "-";
  return [
    t("{0} members", workspace.usage_members ?? 0),
    t("{0} agents", workspace.usage_agents ?? 0),
    t("{0} tasks run", workspace.usage_tasks_run ?? 0),
    formatBytes(workspace.usage_storage_bytes ?? 0),
  ].join(" · ");
}

const LIMIT_GATE_OPTIONS: Array<{ value: string; label: string }> = LIMIT_GATES.map((gate) => ({
  value: gate,
  label: `${resourceTypeLabel(gate)} (${gate})` }));

/** The gates the platform grants a tenant, which a tenant admin may set up to the grant (AC130). */
const GRANT_GATE_OPTIONS: Array<{ value: string; label: string }> = TENANT_GRANT_GATES.map((gate) => ({
  value: gate,
  label: `${resourceTypeLabel(gate)} (${gate})` }));

export function TenantDetail({
  tenantId,
  onBack,
  onSelectWorkspace,
  onSelectUser,
  userRole }: TenantDetailProps) {
  const { data: me } = useMe();
  const effectiveRole = userRole ?? me?.role;
  const canViewPolicy =
    !effectiveRole ||
    effectiveRole === "system_admin" ||
    effectiveRole === "admin" ||
    effectiveRole === "support";
  // A tenant admin sets floors and rooms on its tenant's workspaces, up to the
  // platform grant (AC130). System_admin and billing are not bound by a grant.
  const tenantAdmin = effectiveRole === "admin";
  const canSetLimitOverride =
    effectiveRole === "system_admin" || effectiveRole === "billing" || tenantAdmin;
  // Only system_admin grants a tenant its floors and rooms.
  const canManageGrants = effectiveRole === "system_admin";

  const [activeTab, setActiveTab] = useState<"workspaces" | "users" | "resources" | "policy">("workspaces");

  const { data: tenant, isLoading, isError, error, refetch } = useTenant(tenantId);
  const {
    data: resourcesData,
    isLoading: resourcesLoading,
    isError: resourcesError,
    error: resourcesErrorObj,
    refetch: refetchResources } = useTenantResources(tenantId, activeTab === "resources");
  const legalHoldsQuery = useLegalHolds(effectiveRole === "system_admin");
  const setLimitOverride = useSetTenantLimitOverride();
  const grantsQuery = useTenantLimitCaps(tenantId);
  const grants: Record<string, number> = grantsQuery.data?.limit_caps ?? {};
  const setTenantLimitCap = useSetTenantLimitCap();
  const grantText = (gate: string): string => {
    const granted = grants[gate];
    return granted === undefined ? t("none") : granted.toLocaleString();
  };
  const [grantDialogOpen, setGrantDialogOpen] = useState(false);
  const [grantGate, setGrantGate] = useState<TenantGrantGate>("floors");
  const [grantMode, setGrantMode] = useState<"set" | "release">("set");
  const [grantValue, setGrantValue] = useState("");
  const [grantReason, setGrantReason] = useState("");
  const [grantError, setGrantError] = useState<string | null>(null);
  const [grantNotice, setGrantNotice] = useState<string | null>(null);

  const [overrideDialogOpen, setOverrideDialogOpen] = useState(false);
  const [overrideGate, setOverrideGate] = useState<string>("agents");
  const [overrideMode, setOverrideMode] = useState<"set" | "release">("set");
  const [overrideValue, setOverrideValue] = useState("");
  const [overrideWorkspaceId, setOverrideWorkspaceId] = useState<string>("all");
  const [overrideReason, setOverrideReason] = useState("");
  const [overrideError, setOverrideError] = useState<string | null>(null);
  const [overrideNotice, setOverrideNotice] = useState<string | null>(null);
  // Linking, moving and bulk status are system_admin only; a tenant admin keeps its read-only view.
  const canManageMembership = effectiveRole === "system_admin";
  const [addWorkspaceOpen, setAddWorkspaceOpen] = useState(false);
  const [bulkWorkspaceOpen, setBulkWorkspaceOpen] = useState(false);
  const [workspaceAction, setWorkspaceAction] = useState<{
    kind: "move" | "remove";
    workspace: TenantWorkspace;
  } | null>(null);
  const [addUserOpen, setAddUserOpen] = useState(false);
  const [bulkUserOpen, setBulkUserOpen] = useState(false);
  const back = { label: t("Back to tenants"), onClick: onBack };

  if (isLoading) {
    return (
      <div className="space-y-6">
        <PageHeader title={t("Tenant")} backAction={back} />
        <LoadingState message={t("Loading tenant...")} />
      </div>
    );
  }

  if (isError || !tenant) {
    return (
      <div className="space-y-6">
        <PageHeader title={t("Tenant")} backAction={back} />
        <ErrorState
          title={t("Failed to load tenant")}
          message={error instanceof Error ? error.message : undefined}
          onRetry={refetch}
        />
      </div>
    );
  }

  const hasLegalHold =
    effectiveRole === "system_admin" &&
    (Boolean(tenant.legal_hold) ||
      (legalHoldsQuery.data ?? []).some(
        (h) => !h.released && h.scope_kind === "tenant" && h.scope_id === tenantId,
      ));

  const handleOpenOverrideDialog = () => {
    setOverrideGate(tenantAdmin ? TENANT_GRANT_GATES[0] : "agents");
    setOverrideMode("set");
    setOverrideValue("");
    setOverrideWorkspaceId("all");
    setOverrideReason("");
    setOverrideError(null);
    setOverrideDialogOpen(true);
  };

  const handleSubmitOverride = async (e: React.FormEvent) => {
    e.preventDefault();
    if (setLimitOverride.isPending) return;
    const trimmedReason = overrideReason.trim();
    if (!trimmedReason) {
      setOverrideError(t("A reason is required."));
      return;
    }

    let nextValue: number | null = null;
    if (overrideMode === "set") {
      if (overrideValue.trim() === "") {
        setOverrideError(t("Enter a non-negative integer value."));
        return;
      }
      const parsed = Number(overrideValue);
      if (!Number.isFinite(parsed) || !Number.isInteger(parsed) || parsed < 0) {
        setOverrideError(t("Value must be a non-negative integer."));
        return;
      }
      nextValue = parsed;
    }

    if (tenantAdmin) {
      // The server enforces the grant too; this stops a request it would refuse.
      const granted = grants[overrideGate];
      if (granted === undefined) {
        setOverrideError(t("The platform has not granted this tenant a limit for this gate."));
        return;
      }
      if (nextValue !== null && nextValue > granted) {
        setOverrideError(t("The value is above the limit the platform granted this tenant."));
        return;
      }
    }

    setOverrideError(null);
    try {
      const res = await setLimitOverride.mutateAsync({
        tenantId,
        gate: overrideGate,
        value: nextValue,
        workspace_ids: overrideWorkspaceId !== "all" ? [overrideWorkspaceId] : undefined,
        reason: trimmedReason });
      setOverrideDialogOpen(false);
      setOverrideNotice(
        nextValue === null
          ? t("Released {0} limit override for {1} workspace(s).", res.gate, res.workspace_ids.length)
          : t("Set {0} limit override to {1} for {2} workspace(s).", res.gate, nextValue.toLocaleString(), res.workspace_ids.length),
      );
    } catch (err) {
      setOverrideError(getLimitOverrideErrorMessage(err, t("Failed to set limit override")));
    }
  };

  const handleOpenGrantDialog = () => {
    setGrantGate("floors");
    setGrantMode("set");
    setGrantValue("");
    setGrantReason("");
    setGrantError(null);
    setGrantDialogOpen(true);
  };

  const handleSubmitGrant = async (e: React.FormEvent) => {
    e.preventDefault();
    if (setTenantLimitCap.isPending) return;
    const trimmedReason = grantReason.trim();
    if (!trimmedReason) {
      setGrantError(t("A reason is required."));
      return;
    }

    let nextValue: number | null = null;
    if (grantMode === "set") {
      const parsed = Number(grantValue);
      if (grantValue.trim() === "" || !Number.isInteger(parsed) || parsed < 0) {
        setGrantError(t("Value must be a non-negative integer."));
        return;
      }
      nextValue = parsed;
    }

    setGrantError(null);
    try {
      const res = await setTenantLimitCap.mutateAsync({
        tenantId,
        gate: grantGate,
        value: nextValue,
        reason: trimmedReason });
      setGrantDialogOpen(false);
      setGrantNotice(
        nextValue === null
          ? t("Released the {0} grant.", res.gate)
          : t("Granted up to {0} {1}.", nextValue.toLocaleString(), res.gate),
      );
    } catch (err) {
      setGrantError(getLimitOverrideErrorMessage(err, t("Failed to save the grant")));
    }
  };

  const workspaceScopeOptions = [
    { value: "all", label: t("All workspaces") },
    ...tenant.workspaces.map((ws) => ({
      value: ws.id,
      label: ws.name || ws.slug || ws.id })),
  ];

  return (
    <div className="space-y-6">
      <PageHeader
        title={tenant.name || tenant.id}
        details={
          <>
            <StatusBadge status={tenant.status} />
            {hasLegalHold && <Badge variant="error" label={t("Legal hold")} />}
            <span className="font-mono text-caption text-muted-foreground">
              {t("• ID:")} {tenant.id}
            </span>
          </>
        }
        backAction={back}
      />

      <Card padding={4}>
        <MetadataList columns={3}>
          <MetadataListItem label={t("Workspaces")} tabular>
            <span data-testid="tenant-workspace-count">{tenant.workspace_count}</span>
          </MetadataListItem>
          <MetadataListItem label={t("Max workspaces")} tabular>
            <span data-testid="tenant-max-workspaces">{maxWorkspacesLabel(tenant.max_workspaces)}</span>
          </MetadataListItem>
          <MetadataListItem label={t("Best plan")}>{tenant.best_plan_key || "-"}</MetadataListItem>
          <MetadataListItem label={t("Workspace status")}>
            <span data-testid="tenant-status-summary">{statusSummaryText(tenant.status_summary)}</span>
          </MetadataListItem>
          <MetadataListItem label={t("Last activity")} tabular>
            {tenant.last_activity_at ? new Date(tenant.last_activity_at).toLocaleString() : "-"}
          </MetadataListItem>
        </MetadataList>
      </Card>

      <div className="space-y-4">
        <div className="border-b border-surface-border">
          <TabList
            role="tablist"
            value={activeTab}
            onChange={(value) => {
              if (
                value === "workspaces" ||
                value === "users" ||
                value === "resources" ||
                value === "policy"
              ) {
                setActiveTab(value);
              }
            }}
            aria-label={t("Tenant sections")}
          >
            <Tab value="workspaces" label={t("Workspaces")} />
            <Tab value="users" label={t("Users")} />
            <Tab value="resources" label={t("Resources")} />
            {canViewPolicy && <Tab value="policy" label={t("Policy")} />}
          </TabList>
        </div>

        {activeTab === "workspaces" && (
<>
          <Section variant="transparent" padding={0} className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2 mb-4">
              <Heading level={3}>{t("Workspaces")}</Heading>
              {canManageMembership && (
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    label={t("Change workspace status")}
                    variant="secondary"
                    size="sm"
                    onClick={() => setBulkWorkspaceOpen(true)}
                  />
                  <Button
                    type="button"
                    label={t("Add workspace")}
                    variant="secondary"
                    size="sm"
                    onClick={() => setAddWorkspaceOpen(true)}
                  />
                </div>
              )}
            </div>
            {tenant.workspaces.length === 0 ? (
              <EmptyState
                icon={<Building2 className="size-5" aria-hidden="true" />}
                title={t("This tenant has no workspaces")}
              />
            ) : (
              <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
                <Table density="balanced" dividers="rows" hasHover>
                  <TableHeader>
                    <TableRow isHeaderRow>
                      <TableHeaderCell className="min-w-48">{t("Workspace")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-20">{t("Plan")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-36">{t("Status")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-32">{t("Trial")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-24 text-right">{t("Members")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-40">{t("Owner")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-48">{t("Usage")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-20 text-right">{t("Action")}</TableHeaderCell>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {tenant.workspaces.map((workspace) => (
                      <TableRow key={workspace.id} onClick={() => onSelectWorkspace(workspace.id)}>
                        <TableCell>
                          <div className="min-w-44 break-words font-medium text-foreground">{workspace.name}</div>
                          <div className="break-all font-mono text-caption text-muted-foreground">{workspace.slug}</div>
                        </TableCell>
                        <TableCell>
                          <Text type="supporting" className="whitespace-nowrap">{workspace.plan_key || "-"}</Text>
                        </TableCell>
                        <TableCell>
                          <StatusBadge status={workspace.status} />
                        </TableCell>
                        <TableCell>
                          <TrialCell endsAt={workspace.trial_ends_at} />
                        </TableCell>
                        <TableCell className="text-right">
                          <Text type="body" hasTabularNumbers className="whitespace-nowrap">
                            {workspace.member_count}
                          </Text>
                        </TableCell>
                        <TableCell>
                          <Text type="supporting" className="block min-w-40 break-all">{workspace.owner?.email ?? "-"}</Text>
                        </TableCell>
                        <TableCell>
                          <span
                            data-testid="workspace-usage"
                            title={workspace.usage_day ? t("Usage on {0} (UTC)", workspace.usage_day) : t("No usage recorded yet")}
                          >
                            <Text type="supporting" hasTabularNumbers>
                              {usageSummary(workspace)}
                            </Text>
                          </span>
                        </TableCell>
                        <TableCell className="text-right" onClick={(event) => event.stopPropagation()}>
                          <div className="flex items-center justify-end gap-1 whitespace-nowrap">
                            {canManageMembership && (
                              <>
                                <Button
                                  type="button"
                                  label={t("Move")}
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => setWorkspaceAction({ kind: "move", workspace })}
                                />
                                <Button
                                  type="button"
                                  label={t("Remove")}
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => setWorkspaceAction({ kind: "remove", workspace })}
                                />
                              </>
                            )}
                            <WorkspaceAccountMenu
                              workspaceId={workspace.id}
                              workspaceName={workspace.name}
                              workspaceSlug={workspace.slug}
                              workspaceStatus={workspace.status}
                              role={effectiveRole}
                            />
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </Card>
            )}
          </Section>
        </>
)}

        {activeTab === "users" && (
<>
          {canManageMembership && (
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="button"
                label={t("Change user status")}
                variant="secondary"
                size="sm"
                onClick={() => setBulkUserOpen(true)}
              />
              <Button
                type="button"
                label={t("Add user")}
                variant="secondary"
                size="sm"
                onClick={() => setAddUserOpen(true)}
              />
            </div>
          )}
          {activeTab === "users" && (
            <TenantUsers
              tenantId={tenantId}
              workspaces={tenant.workspaces}
              onSelectUser={onSelectUser ?? (() => {})}
              userRole={effectiveRole}
            />
          )}
        </>
)}

        {activeTab === "resources" && (
<>
          {activeTab === "resources" && (
            <Section variant="transparent" padding={0} className="space-y-6">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Heading level={3}>{t("Resources")}</Heading>
                <div className="flex flex-wrap items-center gap-2">
                  {canManageGrants && (
                    <Button
                      type="button"
                      label={t("Set platform grant")}
                      variant="secondary"
                      size="sm"
                      onClick={handleOpenGrantDialog}
                    />
                  )}
                  {canSetLimitOverride && (
                    <Button
                      type="button"
                      label={t("Set extra limit")}
                      variant="secondary"
                      size="sm"
                      icon={<SlidersHorizontal className="size-3.5" aria-hidden="true" />}
                      onClick={handleOpenOverrideDialog}
                    />
                  )}
                </div>
              </div>

              {grantsQuery.data && (
                <Text type="supporting" hasTabularNumbers as="p">
                  {t("Platform grant: floors {0}, rooms {1}", grantText("floors"), grantText("rooms"))}
                </Text>
              )}

              {overrideNotice && (
                <Banner
                  status="info"
                  role="status"
                  title={overrideNotice}
                />
              )}

              {grantNotice && (
                <Banner
                  status="info"
                  role="status"
                  title={grantNotice}
                />
              )}

              {resourcesLoading && <LoadingState message={t("Loading tenant resources...")} />}

              {resourcesError && (
                <ErrorState
                  title={t("Failed to load tenant resources")}
                  message={
                    resourcesErrorObj instanceof Error
                      ? resourcesErrorObj.message
                      : undefined
                  }
                  onRetry={refetchResources}
                />
              )}

              {!resourcesLoading && !resourcesError && resourcesData && (
                <div className="space-y-6">
                  {!resourcesData.complete && (
                    <Banner
                      status="info"
                      role="status"
                      title={t("Resource counters are partial across the tenant's workspaces.")}
                    />
                  )}

                  {resourcesData.resources.length === 0 ? (
                    <EmptyState
                      icon={<Gauge className="size-5" aria-hidden="true" />}
                      title={t("No resource usage reported")}
                    />
                  ) : (
                    <div className="space-y-4">
                      {resourcesData.resources.map((item: ResourceUsageItem) => {
                        const pct = computeResourcePercent(
                          item.used,
                          item.limit,
                          item.percent,
                        );
                        const resolvedState = resolveResourceState(
                          item.state,
                          pct,
                          item.limit,
                        );
                        const barVariant =
                          resolvedState === "over"
                            ? "error"
                            : resolvedState === "warning"
                              ? "warning"
                              : "success";
                        const label = resourceTypeLabel(item.type, item.label);
                        const usedLabel = formatResourceAmount(item.type, item.used);
                        const limitLabel = formatResourceLimit(item.type, item.limit);

                        return (
                          <div
                            key={item.type || label}
                            data-testid={`resource-row-${item.type}`}
                            data-resource-state={resolvedState}
                            className="space-y-2 border-b border-surface-border pb-4 last:border-b-0 last:pb-0"
                          >
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <div className="flex flex-wrap items-center gap-2">
                                <Text type="body" weight="medium">
                                  {label}
                                </Text>
                                <ResourceStateBadge state={resolvedState} />
                              </div>
                              <Text type="body" hasTabularNumbers>
                                {usedLabel} / {limitLabel}
                                {pct !== null ? ` (${pct}%)` : ""}
                              </Text>
                            </div>
                            {item.limit !== null && item.limit > 0 && (
                              <ProgressBar
                                value={item.used}
                                max={item.limit}
                                variant={barVariant}
                                label={t("{0} usage", label)}
                                isLabelHidden
                              />
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}

                  {resourcesData.workspaces.length > 0 && (
                    <Section variant="transparent" padding={0} className="space-y-3">
                      <Heading level={3}>{t("By Workspace")}</Heading>
                      <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
                        <Table density="compact" dividers="rows" hasHover>
                          <TableHeader>
                            <TableRow isHeaderRow>
                              <TableHeaderCell className="min-w-40">{t("Workspace")}</TableHeaderCell>
                              <TableHeaderCell className="min-w-20">{t("Plan")}</TableHeaderCell>
                              <TableHeaderCell className="min-w-56">{t("Usage")}</TableHeaderCell>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {resourcesData.workspaces.map((ws) => (
                              <TableRow key={ws.workspace_id || ws.workspace_name}>
                                <TableCell>
                                  <Text type="body" weight="medium">
                                    {ws.workspace_name || ws.workspace_id || "-"}
                                  </Text>
                                </TableCell>
                                <TableCell>
                                  <Text type="code" className="whitespace-nowrap">{ws.plan_key || "-"}</Text>
                                </TableCell>
                                <TableCell>
                                  {ws.resources.length === 0 ? (
                                    <Text type="supporting">-</Text>
                                  ) : (
                                    <div className="flex flex-wrap gap-3">
                                      {ws.resources.map((res) => {
                                        const pct = computeResourcePercent(
                                          res.used,
                                          res.limit,
                                          res.percent,
                                        );
                                        const st = resolveResourceState(
                                          res.state,
                                          pct,
                                          res.limit,
                                        );
                                        return (
                                          <div
                                            key={res.type}
                                            className="inline-flex items-center gap-1.5"
                                          >
                                            <Text type="supporting" hasTabularNumbers>
                                              {resourceTypeLabel(res.type, res.label)}:{" "}
                                              {formatResourceAmount(res.type, res.used)} /{" "}
                                              {formatResourceLimit(res.type, res.limit)}
                                              {pct !== null ? ` (${pct}%)` : ""}
                                            </Text>
                                            {(st === "warning" || st === "over") && (
                                              <ResourceStateBadge state={st} />
                                            )}
                                          </div>
                                        );
                                      })}
                                    </div>
                                  )}
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </Card>
                    </Section>
                  )}
                </div>
              )}
            </Section>
          )}
        </>
)}

        {canViewPolicy && activeTab === "policy" && (
          <TenantPolicy tenantId={tenantId} userRole={effectiveRole} embedded />
        )}
      </div>

      {canManageMembership && (
        <>
          {/* Each dialog mounts only while open, so its queries run on demand. */}
          {addWorkspaceOpen && (
            <AddWorkspaceDialog tenantId={tenantId} open onOpenChange={setAddWorkspaceOpen} />
          )}
          {bulkWorkspaceOpen && (
            <BulkStatusDialog
              tenantId={tenantId}
              target="workspaces"
              open
              onOpenChange={setBulkWorkspaceOpen}
              items={tenant.workspaces.map((ws) => ({ id: ws.id, label: ws.name || ws.slug || ws.id }))}
            />
          )}
          {workspaceAction?.kind === "move" && (
            <MoveWorkspaceDialog
              tenantId={tenantId}
              workspaceId={workspaceAction.workspace.id}
              workspaceName={workspaceAction.workspace.name}
              open
              onOpenChange={(open) => {
                if (!open) setWorkspaceAction(null);
              }}
            />
          )}
          {workspaceAction?.kind === "remove" && (
            <RemoveWorkspaceDialog
              tenantId={tenantId}
              workspaceId={workspaceAction.workspace.id}
              workspaceName={workspaceAction.workspace.name}
              open
              onOpenChange={(open) => {
                if (!open) setWorkspaceAction(null);
              }}
            />
          )}
          {addUserOpen && <AddUserDialog tenantId={tenantId} open onOpenChange={setAddUserOpen} />}
          {bulkUserOpen && (
            <BulkUserStatusDialog tenantId={tenantId} open onOpenChange={setBulkUserOpen} />
          )}
        </>
      )}

      {canSetLimitOverride && (
        <Dialog
          isOpen={overrideDialogOpen}
          onOpenChange={(open) => {
            if (!setLimitOverride.isPending) {
              setOverrideDialogOpen(open);
              if (!open) setOverrideError(null);
            }
          }}
          purpose="form"
        >

            <form onSubmit={handleSubmitOverride} className="flex flex-col gap-4">
              <DialogHeader title={t("Set extra limit")} subtitle={t("Override one plan limit gate across workspaces of this tenant, or release an existing override.")} />

              {overrideError && (
                <Banner
                  status="error"
                  role="alert"
                  title={overrideError}
                />
              )}

              <Selector
                label={t("Limit gate")}
                isRequired
                width="100%"
                options={(tenantAdmin ? GRANT_GATE_OPTIONS : LIMIT_GATE_OPTIONS).map((opt) => ({ value: opt.value, label: t(opt.label) }))}
                value={overrideGate}
                onChange={(val) => {
                    if (val) setOverrideGate(val);
                  }}
              />

              {tenantAdmin && (
                <Text type="supporting" hasTabularNumbers as="p">
                  {t("Platform grant for this gate: {0}", grantText(overrideGate))}
                </Text>
              )}

              <RadioList
                label={t("Override action")}
                value={overrideMode}
                onChange={(val) => setOverrideMode(val as "set" | "release")}
                isDisabled={setLimitOverride.isPending}
              >
                <RadioListItem value="set" label={t("Set custom limit")} />
                <RadioListItem value="release" label={t("Release limit (use plan default)")} />
              </RadioList>

              {overrideMode === "set" && (
                <NumberInput
                  label={t("Extra limit value")}
                  id={"override-value-input"}
                  isRequired
                  min={0}
                  step={1}
                  value={overrideValue.trim() === "" ? null : Number(overrideValue)}
                  onChange={(value) => setOverrideValue(value === null ? "" : String(value))}
                  placeholder={t("e.g. 25")}
                  isDisabled={setLimitOverride.isPending}
                  width="100%"
                />
              )}

              <Selector
                label={t("Target workspaces")}
                width="100%"
                options={workspaceScopeOptions.map((opt) => ({ value: opt.value, label: t(opt.label) }))}
                value={overrideWorkspaceId}
                onChange={(val) => {
                    if (val) setOverrideWorkspaceId(val);
                  }}
              />

              <TextArea
                label={t("Reason")}
                id={"override-reason-input"}
                isRequired
                value={overrideReason}
                onChange={(value) => setOverrideReason(value)}
                placeholder={t("Explain why this override is being changed...")}
                rows={3}
                isDisabled={setLimitOverride.isPending}
                width="100%"
              />

              <div className="flex justify-end gap-2">
                <Button
                  type="button"
                  variant="secondary"
                  isDisabled={setLimitOverride.isPending}
                  label={t("Cancel")}
                  onClick={() => ((open) => {
            if (!setLimitOverride.isPending) {
              setOverrideDialogOpen(open);
              if (!open) setOverrideError(null);
            }
          })(false)}
                />
                <Button
                  type="submit"
                  label={t("Save limit")}
                  variant="primary"
                  isLoading={setLimitOverride.isPending}
                  aria-busy={setLimitOverride.isPending || undefined}
                  isDisabled={setLimitOverride.isPending}
                />
              </div>
            </form>

        </Dialog>
      )}

      {canManageGrants && (
        <Dialog
          isOpen={grantDialogOpen}
          onOpenChange={(open) => {
            if (!setTenantLimitCap.isPending) {
              setGrantDialogOpen(open);
              if (!open) setGrantError(null);
            }
          }}
          purpose="form"
        >
          <form onSubmit={handleSubmitGrant} className="flex flex-col gap-4">
            <DialogHeader
              title={t("Set platform grant")}
              subtitle={t("The most a tenant admin may set this gate to on this tenant's workspaces.")}
            />

            {grantError && (
              <Banner
                status="error"
                role="alert"
                title={grantError}
              />
            )}

            <Selector
              label={t("Grant gate")}
              isRequired
              width="100%"
              options={GRANT_GATE_OPTIONS.map((opt) => ({ value: opt.value, label: t(opt.label) }))}
              value={grantGate}
              onChange={(val) => {
                  if (val) setGrantGate(val as TenantGrantGate);
                }}
            />

            <RadioList
              label={t("Grant action")}
              value={grantMode}
              onChange={(val) => setGrantMode(val as "set" | "release")}
              isDisabled={setTenantLimitCap.isPending}
            >
              <RadioListItem value="set" label={t("Set grant")} />
              <RadioListItem value="release" label={t("Release grant")} />
            </RadioList>

            {grantMode === "set" && (
              <NumberInput
                label={t("Granted value")}
                id={"grant-value-input"}
                isRequired
                min={0}
                step={1}
                value={grantValue.trim() === "" ? null : Number(grantValue)}
                onChange={(value) => setGrantValue(value === null ? "" : String(value))}
                placeholder={t("e.g. 24")}
                isDisabled={setTenantLimitCap.isPending}
                width="100%"
              />
            )}

            <TextArea
              label={t("Reason")}
              id={"grant-reason-input"}
              isRequired
              value={grantReason}
              onChange={(value) => setGrantReason(value)}
              placeholder={t("Explain why this grant is being changed...")}
              rows={3}
              isDisabled={setTenantLimitCap.isPending}
              width="100%"
            />

            <div className="flex justify-end gap-2">
              <Button
                type="button"
                variant="secondary"
                isDisabled={setTenantLimitCap.isPending}
                label={t("Cancel")}
                onClick={() => {
                  if (!setTenantLimitCap.isPending) {
                    setGrantDialogOpen(false);
                    setGrantError(null);
                  }
                }}
              />
              <Button
                type="submit"
                label={t("Save grant")}
                variant="primary"
                isLoading={setTenantLimitCap.isPending}
                aria-busy={setTenantLimitCap.isPending || undefined}
                isDisabled={setTenantLimitCap.isPending}
              />
            </div>
          </form>
        </Dialog>
      )}

    </div>
  );
}
