import { useEffect, useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Selector } from "@astryxdesign/core/Selector";
import { TextInput } from "@astryxdesign/core/TextInput";
import { getApiErrorMessage, PlatformApiError } from "../api/client";
import { useCreateUser, useTenants, type SettableStaffRole } from "../api/hooks";
import { t } from "../i18n";

const ROLE_ITEMS: Array<{ value: SettableStaffRole | ""; label: string }> = [
  { value: "", label: "No staff role" },
  { value: "support", label: "Support" },
  { value: "billing", label: "Billing" },
  { value: "admin", label: "Admin" },
  { value: "system_admin", label: "System Admin" },
];

interface CreateUserDialogProps {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  /** A system administrator picks any role and tenant; an admin creates an admin of its own tenant. */
  isSystemAdmin: boolean;
  ownTenantId: string | null;
}

export function CreateUserDialog({ isOpen, onOpenChange, isSystemAdmin, ownTenantId }: CreateUserDialogProps) {
  const createUser = useCreateUser();
  const { data: tenantsData } = useTenants();
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [role, setRole] = useState<SettableStaffRole | "">("");
  const [tenantId, setTenantId] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!isOpen) return;
    setEmail("");
    setName("");
    setRole("");
    setTenantId("");
    setError(null);
  }, [isOpen]);

  const tenants = Array.isArray(tenantsData) ? tenantsData : [];
  const tenantItems = tenants.map((tenant) => ({
    value: tenant.id,
    label: tenant.name ? `${tenant.name} (${tenant.id})` : tenant.id,
  }));

  const needsTenant = isSystemAdmin && role === "admin";
  const canSubmit = !!email.trim() && !createUser.isPending && (!needsTenant || !!tenantId);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canSubmit) return;
    setError(null);
    const vars = isSystemAdmin
      ? { email: email.trim(), name: name.trim(), role, tenant_id: tenantId }
      : { email: email.trim(), name: name.trim(), role: "admin" as const, tenant_id: ownTenantId ?? "" };
    try {
      await createUser.mutateAsync(vars);
      onOpenChange(false);
    } catch (err: unknown) {
      const duplicate = err instanceof PlatformApiError && err.code === "user_exists";
      setError(
        duplicate
          ? t("An account with this email already exists.")
          : getApiErrorMessage(err, t("Failed to create user")),
      );
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onOpenChange={(open) => !createUser.isPending && onOpenChange(open)}
      purpose="form"
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        <DialogHeader
          title={t("Create user")}
          subtitle={
            isSystemAdmin
              ? t("A staff role gives console access. Without one, the account has no console access.")
              : t("Creates an admin of your tenant.")
          }
        />

        <TextInput
          id="create-user-email-input"
          label={t("Email address")}
          type="email"
          value={email}
          onChange={(value) => setEmail(value)}
          placeholder={t("user@example.com")}
          isRequired
          isDisabled={createUser.isPending}
          width="100%"
        />

        <TextInput
          id="create-user-name-input"
          label={t("Name (optional)")}
          value={name}
          onChange={(value) => setName(value)}
          isDisabled={createUser.isPending}
          width="100%"
        />

        {isSystemAdmin && (
          <Selector
            label={t("Staff role")}
            width="100%"
            options={ROLE_ITEMS.map((opt) => ({ value: opt.value, label: t(opt.label) }))}
            value={role}
            onChange={(val) => {
              const nextRole = (val ?? "") as SettableStaffRole | "";
              setRole(nextRole);
              if (nextRole !== "admin") setTenantId("");
            }}
          />
        )}

        {needsTenant && (
          <Selector
            label={t("Tenant")}
            width="100%"
            options={tenantItems.map((opt) => ({ value: opt.value, label: t(opt.label) }))}
            value={tenantId}
            onChange={(val) => setTenantId(val ?? "")}
          />
        )}

        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            isDisabled={createUser.isPending}
            label={t("Cancel")}
            variant="secondary"
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="submit"
            label={t("Create")}
            variant="primary"
            isLoading={createUser.isPending}
            aria-busy={createUser.isPending}
            isDisabled={!canSubmit}
          />
        </div>
      </form>
    </Dialog>
  );
}
