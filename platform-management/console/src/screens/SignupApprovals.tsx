import { useState } from "react";
import { Heading } from "@astryxdesign/core/Heading";
import { Layout, LayoutContent, LayoutHeader } from "@astryxdesign/core/Layout";
import { Section } from "@astryxdesign/core/Section";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { RefreshCw, ShieldCheck } from "@delegora/ui/icons";
import { RowActions } from "../components/RowActions";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { PlatformApiError } from "../api/client";
import { useDecideSignupApproval, useMe, useSignupApprovals } from "../api/hooks";
import type { StaffRole } from "../components/types";
import { t } from "../i18n";
import { PageHeader } from "../components/PageHeader";
import { DATA_TABLE_CLASS } from "../components/tableLayout";

export interface SignupApprovalsProps {
  userRole?: StaffRole;
}

// Public signups wait here for an operator's decision. The operator decision is
// the owner's required human step; nothing else in the signup path waits on a
// person. Only system_admin reads and decides the queue.
export function SignupApprovals({ userRole }: SignupApprovalsProps) {
  const { data: me } = useMe();
  const effectiveRole = userRole ?? me?.role;
  const canAccess = !effectiveRole || effectiveRole === "system_admin";

  const query = useSignupApprovals(canAccess);
  const decide = useDecideSignupApproval();
  const [busyId, setBusyId] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  if (!canAccess) {
    return (
      <div role="region" aria-label={t("Not found")}>
        <ErrorState
          title={t("Not found")}
          message={t("The page you requested was not found or you do not have permission to view it.")}
        />
      </div>
    );
  }

  const users = query.data ?? [];

  const handleDecide = async (id: string, decision: "approve" | "reject") => {
    setBusyId(id);
    setActionError(null);
    try {
      await decide.mutateAsync({ id, decision });
    } catch (err) {
      const message =
        err instanceof PlatformApiError && err.code === "not_pending"
          ? t("This account has already been decided.")
          : t("Failed to record the decision");
      setActionError(message);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <Layout height="auto">
      <LayoutHeader padding={0}>
        <PageHeader
          title={t("Signup approvals")}
          actions={
            <Button
              type="button"
              label={t("Refresh")}
              variant="secondary"
              size="sm"
              onClick={() => query.refetch()}
              isDisabled={query.isFetching}
              isLoading={query.isFetching}
              icon={<RefreshCw className="size-4" aria-hidden="true" />}
              aria-busy={query.isFetching || undefined}
            />
          }
        />
      </LayoutHeader>

      <LayoutContent padding={0}>
        <div className="space-y-6">
          {actionError && <Banner role="alert" status="error" title={actionError} />}

          <Section padding={4}>
            <div className="space-y-4">
              <Heading level={3}>{t("Waiting for approval")}</Heading>
              {query.isLoading && <LoadingState message={t("Loading signups...")} />}

              {query.isError && (
                <ErrorState
                  title={t("Failed to load signups")}
                  message={query.error instanceof Error ? query.error.message : undefined}
                  onRetry={query.refetch}
                />
              )}

              {!query.isLoading && !query.isError && users.length === 0 && (
                <EmptyState
                  icon={<ShieldCheck className="size-5" aria-hidden="true" />}
                  title={t("No signups waiting for approval")}
                  description={t("New public signups appear here until an operator approves or rejects them.")}
                />
              )}

              {!query.isLoading && !query.isError && users.length > 0 && (
                <Table density="compact" dividers="rows" hasHover className={DATA_TABLE_CLASS}>
                  <TableHeader>
                    <TableRow isHeaderRow>
                      <TableHeaderCell className="min-w-44">{t("Email")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-32">{t("Name")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-44">{t("Signed up")}</TableHeaderCell>
                      <TableHeaderCell className="min-w-20 text-right">{t("Actions")}</TableHeaderCell>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {users.map((u) => {
                      const rowBusy = busyId === u.id;
                      return (
                        <TableRow key={u.id}>
                          <TableCell>
                            <Text type="body">{u.email}</Text>
                          </TableCell>
                          <TableCell>
                            <Text type="supporting">{u.name || "—"}</Text>
                          </TableCell>
                          <TableCell>
                            <Text type="supporting" className="whitespace-nowrap">{u.created_at || "—"}</Text>
                          </TableCell>
                          <TableCell className="text-right">
                            <RowActions
                              label={t("signup for {0}", u.email)}
                              actions={[
                                {
                                  label: t("Approve"),
                                  primary: true,
                                  busy: rowBusy,
                                  disabled: rowBusy,
                                  onSelect: () => handleDecide(u.id, "approve"),
                                },
                                {
                                  label: t("Reject"),
                                  busy: rowBusy,
                                  disabled: rowBusy,
                                  onSelect: () => handleDecide(u.id, "reject"),
                                },
                              ]}
                            />
                          </TableCell>
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              )}
            </div>
          </Section>
        </div>
      </LayoutContent>
    </Layout>
  );
}
