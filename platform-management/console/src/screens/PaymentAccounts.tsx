import { useId, useMemo, useState, type FormEvent } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Heading } from "@astryxdesign/core/Heading";
import { Layout, LayoutContent, LayoutHeader } from "@astryxdesign/core/Layout";
import { Section } from "@astryxdesign/core/Section";
import { Selector } from "@astryxdesign/core/Selector";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Coins, Plus, RefreshCw } from "@delegora/ui/icons";
import { getPaymentAccountErrorMessage } from "../api/client";
import {
  useConfirmPaymentAccountVerification,
  useCreatePaymentAccount,
  useCreatePaymentAccountVerification,
  useMe,
  usePaymentAccountAction,
  usePaymentAccounts,
  useStaff,
  useVerifyPaymentAccount,
  type PaymentAccountAction,
} from "../api/hooks";
import type { PaymentAccount, PaymentAccountChange, PaymentAccountVerification } from "../api/schemas";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { PageHeader } from "../components/PageHeader";
import { RowActions, type RowAction } from "../components/RowActions";
import { StatusBadge } from "../components/StatusBadge";
import type { StaffRole } from "../components/types";
import { t } from "../i18n";

export interface PaymentAccountsProps {
  userRole?: StaffRole;
}

// The platform sells in one currency for now; the server refuses any other code.
const DEFAULT_CURRENCY = "vnd";
const CURRENCY_OPTIONS = [{ value: DEFAULT_CURRENCY, label: "VND" }];

interface NoticeState {
  status: "success" | "warning";
  title: string;
  description?: string;
}

interface PendingAction {
  action: PaymentAccountAction;
  account: PaymentAccount;
}

const SHORT_ID_LENGTH = 8;

function maskedNumber(account: PaymentAccount): string {
  return account.account_masked || `****${account.account_last4}`;
}

function formatTime(value: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function stateLabel(account: PaymentAccount): string | undefined {
  switch (account.state) {
    case "active":
      return t("In use");
    case "pending_activation":
      return t("Waiting for activation");
    case "retired":
      return t("Retired");
    default:
      return undefined;
  }
}

// StatusBadge has no entries for these states, so each one borrows the look of a
// state with the same weight and brings its own label.
function stateBadgeStatus(state: PaymentAccount["state"]): string {
  if (state === "pending_activation") return "pending";
  if (state === "retired") return "closed";
  return state;
}

function buildNotice(action: PaymentAccountAction | "create", change: PaymentAccountChange): NoticeState {
  const version = change.payment_account.version;
  const pending = change.pending_orders_affected;
  const lines: string[] = [];
  if (change.single_admin_assumed) {
    lines.push(
      t("Single administrator assumed: the creator approved their own version because no other system administrator is active."),
    );
  }
  if (action === "activate" && pending > 0) {
    lines.push(t("{0} pending orders keep the payment instructions of the replaced account until they expire.", pending));
  }
  if (action === "retire" && pending > 0) {
    lines.push(t("{0} pending orders keep the payment instructions of this account until they expire.", pending));
  }
  const titles = {
    create: t("Version {0} was created and waits for approval and activation.", version),
    approve: t("Version {0} was approved.", version),
    activate: t("Version {0} is now in use.", version),
    retire: t("Version {0} was retired.", version),
  };
  return {
    status: lines.length > 0 ? "warning" : "success",
    title: titles[action],
    description: lines.length > 0 ? lines.join(" ") : undefined,
  };
}

export function PaymentAccounts({ userRole }: PaymentAccountsProps) {
  const { data: me } = useMe();
  const effectiveRole = userRole ?? me?.role;
  // payment_account.read and payment_account.manage are held by system_admin only.
  const canRead = !effectiveRole || effectiveRole === "system_admin";
  const canManage = effectiveRole === "system_admin";

  const query = usePaymentAccounts(canRead);
  const staff = useStaff(canRead);
  const createAccount = useCreatePaymentAccount();
  const approveAccount = usePaymentAccountAction("approve");
  const activateAccount = usePaymentAccountAction("activate");
  const retireAccount = usePaymentAccountAction("retire");
  const verifyAccount = useVerifyPaymentAccount();
  const createVerification = useCreatePaymentAccountVerification();
  const confirmVerification = useConfirmPaymentAccountVerification();

  const [notice, setNotice] = useState<NoticeState | null>(null);
  const [pendingAction, setPendingAction] = useState<PendingAction | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [currency, setCurrency] = useState(DEFAULT_CURRENCY);
  const [bankBin, setBankBin] = useState("");
  const [bankShortName, setBankShortName] = useState("");
  const [accountNumber, setAccountNumber] = useState("");
  const [accountName, setAccountName] = useState("");
  const [changeReason, setChangeReason] = useState("");
  const [createError, setCreateError] = useState<string | null>(null);

  const [verifyTarget, setVerifyTarget] = useState<PaymentAccount | null>(null);
  const [verifyNumber, setVerifyNumber] = useState("");
  const [verifyMatch, setVerifyMatch] = useState<boolean | null>(null);
  const [verifyError, setVerifyError] = useState<string | null>(null);

  // The test transfer: the code lives here only while the dialog is open.
  const [transferTarget, setTransferTarget] = useState<PaymentAccount | null>(null);
  const [transferCode, setTransferCode] = useState<PaymentAccountVerification | null>(null);
  const [transferReference, setTransferReference] = useState("");
  const [transferError, setTransferError] = useState<string | null>(null);

  const transferReferenceId = useId();
  const bankBinId = useId();
  const verifyNumberId = useId();
  const bankShortNameId = useId();
  const accountNumberId = useId();
  const accountNameId = useId();
  const reasonId = useId();

  const emailByUserId = useMemo(() => {
    const map = new Map<string, string>();
    for (const member of staff.data ?? []) {
      if (member.email) map.set(member.user_id, member.email);
    }
    return map;
  }, [staff.data]);

  const groups = useMemo(() => {
    const byCurrency = new Map<string, PaymentAccount[]>();
    for (const account of query.data ?? []) {
      const list = byCurrency.get(account.currency) ?? [];
      list.push(account);
      byCurrency.set(account.currency, list);
    }
    return [...byCurrency.entries()]
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([code, accounts]) => ({
        currency: code,
        accounts: [...accounts].sort((a, b) => b.version - a.version),
      }));
  }, [query.data]);

  if (!canRead) {
    return (
      <div role="region" aria-label={t("Not found")}>
        <ErrorState
          title={t("Not found")}
          message={t("The page you requested was not found or you do not have permission to view it.")}
        />
      </div>
    );
  }

  // Staff ids come from the staff list; without a match the id is shortened so the
  // row still tells two people apart, and no email is guessed.
  const person = (id: string): string => {
    if (!id) return "—";
    return emailByUserId.get(id) ?? id.slice(0, SHORT_ID_LENGTH);
  };

  const clearCreateForm = () => {
    setCurrency(DEFAULT_CURRENCY);
    setBankBin("");
    setBankShortName("");
    setAccountNumber("");
    setAccountName("");
    setChangeReason("");
    setCreateError(null);
  };

  const openCreate = () => {
    clearCreateForm();
    setCreateOpen(true);
  };

  const closeCreate = () => {
    clearCreateForm();
    createAccount.reset();
    setCreateOpen(false);
  };

  const canSubmitCreate =
    bankBin.trim() !== "" &&
    bankShortName.trim() !== "" &&
    accountNumber.trim() !== "" &&
    accountName.trim() !== "" &&
    changeReason.trim() !== "" &&
    !createAccount.isPending;

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    if (!canSubmitCreate) return;
    setCreateError(null);
    try {
      const change = await createAccount.mutateAsync({
        currency,
        bank_bin: bankBin.trim(),
        bank_short_name: bankShortName.trim(),
        account_number: accountNumber.trim(),
        account_name: accountName.trim(),
        change_reason: changeReason.trim(),
      });
      // The number leaves this component and the mutation cache with the request.
      closeCreate();
      setNotice(buildNotice("create", change));
    } catch (err) {
      setCreateError(getPaymentAccountErrorMessage(err, t("Failed to create the payment account")));
    }
  };

  const openVerify = (account: PaymentAccount) => {
    setVerifyNumber("");
    setVerifyMatch(null);
    setVerifyError(null);
    setVerifyTarget(account);
  };

  const closeVerify = () => {
    // The typed number leaves this component with the dialog.
    setVerifyNumber("");
    setVerifyMatch(null);
    setVerifyError(null);
    verifyAccount.reset();
    setVerifyTarget(null);
  };

  const handleVerify = async (e: FormEvent) => {
    e.preventDefault();
    if (!verifyTarget || verifyNumber.trim() === "" || verifyAccount.isPending) return;
    setVerifyMatch(null);
    setVerifyError(null);
    try {
      const answer = await verifyAccount.mutateAsync({ id: verifyTarget.id, account_number: verifyNumber.trim() });
      setVerifyMatch(answer.match);
    } catch (err) {
      setVerifyError(getPaymentAccountErrorMessage(err, t("Failed to check the account number")));
    }
  };

  const openTransfer = (account: PaymentAccount) => {
    setTransferCode(null);
    setTransferReference("");
    setTransferError(null);
    setTransferTarget(account);
  };

  const closeTransfer = () => {
    // The code leaves this component with the dialog.
    setTransferCode(null);
    setTransferReference("");
    setTransferError(null);
    createVerification.reset();
    setTransferTarget(null);
  };

  const handleMakeCode = async () => {
    if (!transferTarget) return;
    setTransferError(null);
    try {
      setTransferCode(await createVerification.mutateAsync({ id: transferTarget.id }));
    } catch (err) {
      setTransferError(getPaymentAccountErrorMessage(err, t("Failed to make the test transfer code")));
    }
  };

  const handleConfirmTransfer = async (e: FormEvent) => {
    e.preventDefault();
    if (!transferTarget || transferReference.trim() === "" || confirmVerification.isPending) return;
    setTransferError(null);
    try {
      const answer = await confirmVerification.mutateAsync({
        id: transferTarget.id,
        bank_reference: transferReference.trim(),
      });
      closeTransfer();
      setNotice({
        status: answer.single_admin_assumed ? "warning" : "success",
        title: t("Version {0} is verified by the test transfer.", answer.payment_account.version),
        description: answer.single_admin_assumed
          ? t("Single administrator assumed: the person who made the code confirmed it because no other system administrator is active.")
          : undefined,
      });
    } catch (err) {
      setTransferError(getPaymentAccountErrorMessage(err, t("Failed to confirm the test transfer")));
    }
  };

  const mutationFor = (action: PaymentAccountAction) =>
    action === "approve" ? approveAccount : action === "activate" ? activateAccount : retireAccount;

  const actionFailure = (action: PaymentAccountAction) =>
    action === "approve"
      ? t("Failed to approve the version")
      : action === "activate"
        ? t("Failed to activate the version")
        : t("Failed to retire the version");

  const openAction = (action: PaymentAccountAction, account: PaymentAccount) => {
    setActionError(null);
    setPendingAction({ action, account });
  };

  const closeAction = () => {
    setPendingAction(null);
    setActionError(null);
  };

  const handleConfirm = async () => {
    if (!pendingAction) return;
    const { action, account } = pendingAction;
    setActionError(null);
    try {
      const change = await mutationFor(action).mutateAsync({ id: account.id });
      setPendingAction(null);
      setNotice(buildNotice(action, change));
    } catch (err) {
      setActionError(getPaymentAccountErrorMessage(err, actionFailure(action)));
    }
  };

  const rowActions = (account: PaymentAccount): RowAction[] => {
    if (!canManage) return [];
    const actions: RowAction[] = [];
    if (account.state === "pending_activation") {
      if (!account.approved_by) {
        actions.push({ label: t("Approve"), onSelect: () => openAction("approve", account) });
      }
      if (!account.verified_at) {
        actions.push({ label: t("Test transfer"), onSelect: () => openTransfer(account) });
      }
      actions.push({ label: t("Activate"), primary: true, onSelect: () => openAction("activate", account) });
    }
    if (account.state === "pending_activation" || account.state === "active") {
      actions.push({ label: t("Retire"), destructive: true, onSelect: () => openAction("retire", account) });
    }
    actions.push({ label: t("Check number"), onSelect: () => openVerify(account) });
    return actions;
  };

  const actionBusy = approveAccount.isPending || activateAccount.isPending || retireAccount.isPending;

  const dialogCopy = (target: PendingAction) => {
    const code = target.account.currency.toUpperCase();
    switch (target.action) {
      case "approve":
        return {
          title: t("Approve version {0}", target.account.version),
          body: t("Approving does not put the account in use. Activate it as a separate step."),
          confirm: t("Approve"),
          destructive: false,
        };
      case "activate":
        return {
          title: t("Activate version {0}", target.account.version),
          body: t(
            "From activation, new {0} orders show this account. Pending orders that already show the account in use keep its payment instructions until they expire.",
            code,
          ),
          confirm: t("Activate"),
          destructive: false,
        };
      case "retire":
        return {
          title: t("Retire version {0}", target.account.version),
          body:
            target.account.state === "active"
              ? t(
                  "New {0} orders will have no account in use until another version is activated. Pending orders keep the payment instructions they already show until they expire.",
                  code,
                )
              : t("This version will never be used."),
          confirm: t("Retire"),
          destructive: true,
        };
    }
  };

  const copy = pendingAction ? dialogCopy(pendingAction) : null;

  return (
    <Layout height="auto">
      <LayoutHeader padding={0}>
        <PageHeader
          title={t("Payment accounts")}
          actions={
            <div className="flex items-center gap-2">
              <Button
                type="button"
                label={t("Refresh")}
                variant="secondary"
                size="sm"
                icon={<RefreshCw className="size-4" aria-hidden="true" />}
                isLoading={query.isFetching}
                isDisabled={query.isFetching}
                aria-busy={query.isFetching || undefined}
                onClick={() => query.refetch()}
              />
              {canManage && (
                <Button
                  type="button"
                  label={t("New version")}
                  variant="primary"
                  size="sm"
                  icon={<Plus className="size-4" aria-hidden="true" />}
                  onClick={openCreate}
                />
              )}
            </div>
          }
        />
      </LayoutHeader>

      <LayoutContent padding={0}>
        <div className="space-y-6">
          {notice && (
            <Banner
              status={notice.status}
              title={notice.title}
              description={notice.description}
              isDismissable
              onDismiss={() => setNotice(null)}
            />
          )}

          {query.isLoading && <LoadingState message={t("Loading payment accounts...")} />}

          {query.isError && (
            <ErrorState
              title={t("Failed to load payment accounts")}
              message={query.error instanceof Error ? query.error.message : undefined}
              onRetry={query.refetch}
            />
          )}

          {!query.isLoading && !query.isError && groups.length === 0 && (
            <EmptyState
              icon={<Coins className="size-5" aria-hidden="true" />}
              title={t("No payment accounts yet")}
            />
          )}

          {!query.isLoading &&
            !query.isError &&
            groups.map((group) => {
              const inUse = group.accounts.find((a) => a.state === "active");
              return (
                <Section key={group.currency} padding={4}>
                  <div className="space-y-4">
                    <div className="space-y-1">
                      <Heading level={3}>{group.currency.toUpperCase()}</Heading>
                      <Text type="supporting" color="secondary" as="div">
                        {inUse
                          ? t("In use: {0} {1}", inUse.bank_short_name, maskedNumber(inUse))
                          : t("No account in use")}
                      </Text>
                    </div>
                    <Table density="compact" dividers="rows" hasHover>
                      <TableHeader>
                        <TableRow isHeaderRow>
                          <TableHeaderCell>{t("Version")}</TableHeaderCell>
                          <TableHeaderCell>{t("Bank")}</TableHeaderCell>
                          <TableHeaderCell>{t("Account")}</TableHeaderCell>
                          <TableHeaderCell>{t("State")}</TableHeaderCell>
                          <TableHeaderCell>{t("Reason")}</TableHeaderCell>
                          <TableHeaderCell>{t("History")}</TableHeaderCell>
                          {canManage && <TableHeaderCell className="text-right">{t("Actions")}</TableHeaderCell>}
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {group.accounts.map((account) => (
                          <TableRow key={account.id}>
                            <TableCell>
                              <Text type="body">{account.version}</Text>
                            </TableCell>
                            <TableCell>
                              <div className="min-w-0">
                                <div className="font-medium text-foreground">{account.bank_short_name || "—"}</div>
                                <div className="font-mono text-caption text-muted-foreground">{account.bank_bin}</div>
                              </div>
                            </TableCell>
                            <TableCell>
                              <span className="font-mono">{maskedNumber(account)}</span>
                            </TableCell>
                            <TableCell>
                              <div className="space-y-1">
                                <StatusBadge status={stateBadgeStatus(account.state)} label={stateLabel(account)} />
                                {account.state === "pending_activation" && (
                                  <Text type="supporting" color="secondary" as="div">
                                    {account.verified_at
                                      ? t("Verified by test transfer")
                                      : account.verification_expires_at
                                        ? t("Test transfer code waits")
                                        : t("Not verified")}
                                  </Text>
                                )}
                                {account.single_admin_assumed && (
                                  <Text type="supporting" color="secondary" as="div">
                                    {t("Single administrator assumed")}
                                  </Text>
                                )}
                              </div>
                            </TableCell>
                            <TableCell>
                              <Text type="supporting">{account.change_reason || "—"}</Text>
                            </TableCell>
                            <TableCell>
                              <div className="space-y-0.5">
                                <Text type="supporting" as="div">
                                  {t("Created by {0}", person(account.created_by))} · {formatTime(account.created_at)}
                                </Text>
                                {account.approved_at && (
                                  <Text type="supporting" as="div">
                                    {t("Approved by {0}", person(account.approved_by))} · {formatTime(account.approved_at)}
                                  </Text>
                                )}
                                {account.activated_at && (
                                  <Text type="supporting" as="div">
                                    {t("Activated by {0}", person(account.activated_by))} · {formatTime(account.activated_at)}
                                  </Text>
                                )}
                                {account.retired_at && (
                                  <Text type="supporting" as="div">
                                    {t("Retired {0}", formatTime(account.retired_at))}
                                  </Text>
                                )}
                              </div>
                            </TableCell>
                            {canManage && (
                              <TableCell className="text-right">
                                <RowActions
                                  label={t("payment account version {0}", account.version)}
                                  actions={rowActions(account).map((a) => ({
                                    ...a,
                                    disabled: a.disabled || actionBusy,
                                  }))}
                                />
                              </TableCell>
                            )}
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                </Section>
              );
            })}
        </div>
      </LayoutContent>

      <Dialog
        isOpen={createOpen}
        onOpenChange={(open) => {
          if (!open && !createAccount.isPending) closeCreate();
        }}
        purpose="form"
        width={512}
        maxHeight="85vh"
      >
        <form onSubmit={handleCreate} className="space-y-4" autoComplete="off">
          <DialogHeader
            title={t("New payment account version")}
            subtitle={t("The account number is stored sealed and cannot be shown again.")}
          />

          {createError && <Banner status="error" role="alert" title={createError} />}

          <Selector
            label={t("Currency")}
            width="100%"
            options={CURRENCY_OPTIONS}
            value={currency}
            onChange={(val) => {
              if (typeof val === "string") setCurrency(val);
            }}
          />

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <TextInput
              label={t("Bank code (BIN)")}
              id={bankBinId}
              isRequired
              width="100%"
              value={bankBin}
              onChange={(value) => setBankBin(value)}
              autoComplete="off"
              isDisabled={createAccount.isPending}
            />
            <TextInput
              label={t("Bank short name")}
              id={bankShortNameId}
              isRequired
              width="100%"
              value={bankShortName}
              onChange={(value) => setBankShortName(value)}
              autoComplete="off"
              isDisabled={createAccount.isPending}
            />
          </div>

          <TextInput
            label={t("Account number")}
            id={accountNumberId}
            type="password"
            isRequired
            width="100%"
            value={accountNumber}
            onChange={(value) => setAccountNumber(value)}
            autoComplete="off"
            isDisabled={createAccount.isPending}
          />

          <TextInput
            label={t("Account name")}
            id={accountNameId}
            isRequired
            width="100%"
            value={accountName}
            onChange={(value) => setAccountName(value)}
            autoComplete="off"
            isDisabled={createAccount.isPending}
          />

          <TextArea
            label={t("Reason for the change")}
            id={reasonId}
            isRequired
            width="100%"
            rows={3}
            value={changeReason}
            onChange={(value) => setChangeReason(value)}
            isDisabled={createAccount.isPending}
          />

          <div className="flex justify-end gap-2">
            <Button
              type="button"
              label={t("Cancel")}
              variant="secondary"
              onClick={closeCreate}
              isDisabled={createAccount.isPending}
            />
            <Button
              type="submit"
              label={t("Create version")}
              variant="primary"
              isLoading={createAccount.isPending}
              aria-busy={createAccount.isPending || undefined}
              isDisabled={!canSubmitCreate}
            />
          </div>
        </form>
      </Dialog>

      <Dialog
        isOpen={verifyTarget !== null}
        onOpenChange={(open) => {
          if (!open && !verifyAccount.isPending) closeVerify();
        }}
        purpose="form"
        width={480}
      >
        {verifyTarget && (
          <form onSubmit={handleVerify} className="space-y-4" autoComplete="off">
            <DialogHeader
              title={t("Check the account number of version {0}", verifyTarget.version)}
              subtitle={`${verifyTarget.bank_short_name} ${maskedNumber(verifyTarget)} · ${verifyTarget.currency.toUpperCase()}`}
            />
            {verifyError && <Banner status="error" role="alert" title={verifyError} />}
            {verifyMatch === true && <Banner status="success" role="status" title={t("The number matches this version.")} />}
            {verifyMatch === false && (
              <Banner status="warning" role="status" title={t("The number does not match this version.")} />
            )}
            <TextInput
              label={t("Type the account number again to compare")}
              id={verifyNumberId}
              type="password"
              isRequired
              width="100%"
              value={verifyNumber}
              onChange={(value) => {
                setVerifyNumber(value);
                setVerifyMatch(null);
              }}
              autoComplete="off"
              isDisabled={verifyAccount.isPending}
            />
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                label={t("Close")}
                variant="secondary"
                onClick={closeVerify}
                isDisabled={verifyAccount.isPending}
              />
              <Button
                type="submit"
                label={t("Check")}
                variant="primary"
                isLoading={verifyAccount.isPending}
                aria-busy={verifyAccount.isPending || undefined}
                isDisabled={verifyNumber.trim() === "" || verifyAccount.isPending}
              />
            </div>
          </form>
        )}
      </Dialog>

      <Dialog
        isOpen={transferTarget !== null}
        onOpenChange={(open) => {
          if (!open && !confirmVerification.isPending && !createVerification.isPending) closeTransfer();
        }}
        purpose="form"
        width={512}
      >
        {transferTarget && (
          <form onSubmit={handleConfirmTransfer} className="space-y-4" autoComplete="off">
            <DialogHeader
              title={t("Test transfer for version {0}", transferTarget.version)}
              subtitle={`${transferTarget.bank_short_name} ${maskedNumber(transferTarget)} · ${transferTarget.currency.toUpperCase()}`}
            />
            {transferError && <Banner status="error" role="alert" title={transferError} />}
            {transferCode ? (
              <div className="space-y-2">
                <Text type="body" as="div">
                  {t(
                    "Transfer {0} {1} to this account with the code below in the transfer note. The code is shown only now and works once, until {2}.",
                    transferCode.amount,
                    transferCode.currency.toUpperCase(),
                    formatTime(transferCode.expires_at),
                  )}
                </Text>
                <div className="font-mono text-lg" aria-label={t("Test transfer code")}>
                  {transferCode.code}
                </div>
                <Text type="supporting" color="secondary" as="div">
                  {t("A payment webhook verifies the version when the transfer arrives. Without a webhook, a second system administrator confirms it below.")}
                </Text>
              </div>
            ) : (
              <Button
                type="button"
                label={transferTarget.verification_expires_at ? t("Make a new code (replaces the old one)") : t("Make a code")}
                variant="secondary"
                isLoading={createVerification.isPending}
                aria-busy={createVerification.isPending || undefined}
                isDisabled={createVerification.isPending}
                onClick={handleMakeCode}
              />
            )}
            <TextInput
              label={t("Bank reference of the transfer")}
              id={transferReferenceId}
              width="100%"
              value={transferReference}
              onChange={(value) => setTransferReference(value)}
              autoComplete="off"
              isDisabled={confirmVerification.isPending}
            />
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                label={t("Close")}
                variant="secondary"
                onClick={closeTransfer}
                isDisabled={confirmVerification.isPending}
              />
              <Button
                type="submit"
                label={t("Confirm transfer received")}
                variant="primary"
                isLoading={confirmVerification.isPending}
                aria-busy={confirmVerification.isPending || undefined}
                isDisabled={transferReference.trim() === "" || confirmVerification.isPending}
              />
            </div>
          </form>
        )}
      </Dialog>

      <Dialog
        isOpen={pendingAction !== null}
        onOpenChange={(open) => {
          if (!open && !actionBusy) closeAction();
        }}
        purpose="info"
        width={480}
      >
        {pendingAction && copy && (
          <div className="space-y-4">
            <DialogHeader
              title={copy.title}
              subtitle={`${pendingAction.account.bank_short_name} ${maskedNumber(pendingAction.account)} · ${pendingAction.account.currency.toUpperCase()}`}
            />
            <Text type="body" as="div">
              {copy.body}
            </Text>
            {pendingAction.action === "activate" && !pendingAction.account.approved_by && (
              <Banner
                status="warning"
                title={t(
                  "This version is not approved yet. It activates only if you are the only active system administrator; otherwise a second system administrator must approve it first.",
                )}
              />
            )}
            {actionError && <Banner status="error" role="alert" title={actionError} />}
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                label={t("Cancel")}
                variant="secondary"
                onClick={closeAction}
                isDisabled={actionBusy}
              />
              <Button
                type="button"
                label={copy.confirm}
                variant={copy.destructive ? "destructive" : "primary"}
                isLoading={actionBusy}
                aria-busy={actionBusy || undefined}
                isDisabled={actionBusy}
                onClick={handleConfirm}
              />
            </div>
          </div>
        )}
      </Dialog>
    </Layout>
  );
}
