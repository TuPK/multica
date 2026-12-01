import { useState } from "react";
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
import { Button } from "@astryxdesign/core/Button";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Banner } from "@astryxdesign/core/Banner";
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput";
import { Search, Users as UsersIcon } from "@delegora/ui/icons";
import { UserAccountMenu } from "./UserAccountMenu";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { LoadingState } from "../components/LoadingState";
import { ErrorState } from "../components/ErrorState";
import { EmptyState } from "../components/EmptyState";
import { CreateUserDialog } from "./CreateUserDialog";
import { ExtendTrialDialog } from "./ExtendTrialDialog";
import { useMe, useUsers } from "../api/hooks";
import type { User } from "../api/schemas";
import { t } from "../i18n";

interface UsersProps {
  onSelectUser: (id: string) => void;
}

export function Users({ onSelectUser }: UsersProps) {
  const [search, setSearch] = useState("");
  const [createOpen, setCreateOpen] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [trialOpen, setTrialOpen] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const { data: me } = useMe();
  // Extending trials is a system_admin decision; other roles see no selection column.
  const canExtendTrial = me?.role === "system_admin";
  const canControlAccount = me?.role === "system_admin" || me?.role === "support";
  const canDeleteAccount = me?.role === "system_admin";
  const canCreateUser = me?.role === "system_admin" || me?.role === "admin";
  const {
    data,
    isLoading,
    isError,
    error,
    refetch,
    hasNextPage,
    fetchNextPage,
    isFetchingNextPage,
  } = useUsers({
    q: search || undefined,
  });

  const users: User[] = Array.isArray(data)
    ? data
    : (data as unknown as { users?: User[] })?.users || [];
  const selectedAccounts = users
    .filter((user) => selectedIds.includes(user.id))
    .map((user) => ({ id: user.id, email: user.email }));
  const toggleSelected = (id: string, on: boolean) =>
    setSelectedIds((prev) => (on ? [...prev, id] : prev.filter((x) => x !== id)));

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Users")}
        actions={
          canCreateUser ? (
            <Button label={t("Create user")} variant="primary" size="sm" onClick={() => setCreateOpen(true)} />
          ) : undefined
        }
      />

      {canCreateUser && (
        <CreateUserDialog
          isOpen={createOpen}
          onOpenChange={setCreateOpen}
          isSystemAdmin={me?.role === "system_admin"}
          ownTenantId={me?.tenant_id ?? null}
        />
      )}

      {notice && <Banner status="success" title={notice} />}

      <div className="flex flex-wrap items-center gap-2">
        {canExtendTrial && (
          <ExtendTrialDialog
            isOpen={trialOpen}
            onOpenChange={setTrialOpen}
            accounts={selectedAccounts}
            onDone={(message) => {
              setNotice(message);
              setSelectedIds([]);
            }}
          />
        )}
        {canExtendTrial && (
          <Button
            label={t("Extend trial")}
            variant="secondary"
            size="sm"
            isDisabled={selectedIds.length === 0}
            onClick={() => setTrialOpen(true)}
          />
        )}
        <div className="w-full max-w-sm">
        <TextInput
          type="search"
          label={t("Search users")}
          isLabelHidden
          width="100%"
          startIcon={<Search className="size-4" aria-hidden="true" />}
          hasClear
          value={search}
          onChange={(value) => setSearch(value)}
          placeholder={t("Search by email or name...")}
        />
        </div>
      </div>

      {isLoading && <LoadingState message={t("Loading users...")} />}

      {isError && (
        <ErrorState
          title={t("Failed to load users")}
          message={error instanceof Error ? error.message : undefined}
          onRetry={refetch}
        />
      )}

      {!isLoading && !isError && users.length === 0 && (
        <EmptyState
          icon={<UsersIcon className="size-5" aria-hidden="true" />}
          title={t("No users found")}
          description={
            search
              ? t("No users matched your search query.")
              : t("There are currently no registered users.")
          }
          actions={
            search ? (
              <Button label={t("Clear search")} variant="secondary" size="sm" onClick={() => setSearch("")} />
            ) : undefined
          }
        />
      )}

      {!isLoading && !isError && users.length > 0 && (
        <div className="space-y-4">
          <Card padding={0} className="overflow-x-auto">
            <Table density="balanced" dividers="rows" hasHover>
              <TableHeader>
                <TableRow isHeaderRow>
                  {canExtendTrial && <TableHeaderCell>{t("Select")}</TableHeaderCell>}
                  <TableHeaderCell>{t("Email")}</TableHeaderCell>
                  <TableHeaderCell>{t("Name")}</TableHeaderCell>
                  <TableHeaderCell>{t("Status")}</TableHeaderCell>
                  <TableHeaderCell className="text-right">{t("Workspaces")}</TableHeaderCell>
                  <TableHeaderCell>{t("Created")}</TableHeaderCell>
                  <TableHeaderCell>{t("Trial")}</TableHeaderCell>
                  <TableHeaderCell className="text-right">{t("Action")}</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {users.map((user: User) => (
                  <TableRow key={user.id} onClick={() => onSelectUser(user.id)}>
                    {canExtendTrial && (
                      <TableCell onClick={(event) => event.stopPropagation()}>
                        <CheckboxInput
                          id={`select-user-${user.id}`}
                          label={t("Select {0}", user.email)}
                          isLabelHidden
                          value={selectedIds.includes(user.id)}
                          onChange={(checked) => toggleSelected(user.id, checked)}
                        />
                      </TableCell>
                    )}
                    <TableCell>
                      <div className="max-w-60 truncate font-medium text-foreground" title={user.email}>
                        {user.email}
                      </div>
                      <div
                        className="max-w-44 truncate font-mono text-caption text-muted-foreground"
                        title={user.id}
                      >
                        {user.id}
                      </div>
                    </TableCell>
                    <TableCell>
                      <Text type="body">{user.name || "-"}</Text>
                    </TableCell>
                    <TableCell>
                      <StatusBadge status={user.status} />
                    </TableCell>
                    <TableCell className="text-right">
                      <Text type="body" hasTabularNumbers>
                        {user.memberships_count}
                      </Text>
                    </TableCell>
                    <TableCell>
                      <Text type="supporting" hasTabularNumbers>
                        {user.created_at ? new Date(user.created_at).toLocaleString() : "-"}
                      </Text>
                    </TableCell>
                    <TableCell>
                      <TrialCell endsAt={user.trial_ends_at} />
                    </TableCell>
                    <TableCell className="text-right" onClick={(event) => event.stopPropagation()}>
                      <UserAccountMenu
                        userId={user.id}
                        email={user.email}
                        accountStatus={user.status}
                        canControlAccount={canControlAccount}
                        canDeleteAccount={canDeleteAccount && user.status !== "deleted"}
                        canQuickAssign={me?.role === "system_admin"}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>

          {hasNextPage && (
            <div className="flex justify-center pt-2">
              <Button
                label={t("Load more")}
                variant="secondary"
                onClick={() => fetchNextPage()}
                isDisabled={isFetchingNextPage}
                isLoading={isFetchingNextPage}
                aria-busy={isFetchingNextPage}
              />
            </div>
          )}
        </div>
      )}
    </div>
  );
}

const DAY_MS = 24 * 60 * 60 * 1000;

/** The trial end date, with the days left, or "Expired" once it has passed. */
export function TrialCell({ endsAt, now = Date.now() }: { endsAt: string | null; now?: number }) {
  if (!endsAt) {
    return <Text type="supporting">-</Text>;
  }
  const end = new Date(endsAt).getTime();
  if (Number.isNaN(end)) {
    return <Text type="supporting">-</Text>;
  }
  const daysLeft = Math.ceil((end - now) / DAY_MS);
  return (
    <div>
      <Text type="body" hasTabularNumbers>
        {new Date(endsAt).toLocaleDateString()}
      </Text>
      <Text type="supporting" className={daysLeft <= 0 ? "text-destructive" : "text-muted-foreground"}>
        {daysLeft <= 0 ? t("Expired") : t("{0} days left", daysLeft)}
      </Text>
    </div>
  );
}
