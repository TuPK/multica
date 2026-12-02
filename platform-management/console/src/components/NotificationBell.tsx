import { useState } from "react";
import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Popover } from "@astryxdesign/core/Popover";
import { Bell, CheckCheck } from "@delegora/ui/icons";
import {
  useMarkAllNotificationsRead,
  useMarkNotificationRead,
  useNotifications,
  useUnreadNotificationCount,
} from "../api/hooks";
import type { Notification } from "../api/schemas";
import { t } from "../i18n";
import { LoadingState } from "./LoadingState";

/** The badge text for an unread count: empty when nothing is unread, "99+" above 99. */
export function unreadBadgeLabel(count: number): string {
  if (count <= 0) return "";
  return count > 99 ? "99+" : String(count);
}

function formatTime(value: string): string {
  return value ? new Date(value).toLocaleString() : "";
}

interface NotificationBellProps {
  /** Opens the screen a notice points to. */
  onNavigate: (screen: string) => void;
}

// The bell in the header: the unread count, and a list of the signed-in member's
// notices. Choosing a notice marks it read and opens its screen.
export function NotificationBell({ onNavigate }: NotificationBellProps) {
  const [open, setOpen] = useState(false);
  const unread = useUnreadNotificationCount();
  const list = useNotifications(open);
  const markRead = useMarkNotificationRead();
  const markAll = useMarkAllNotificationsRead();

  const count = unread.data ?? 0;
  const badge = unreadBadgeLabel(count);

  // The screen opens whether or not the mark succeeds: the queue on that screen
  // is the same either way.
  const openNotification = (notice: Notification) => {
    const go = () => {
      setOpen(false);
      onNavigate(notice.destination);
    };
    if (notice.read) {
      go();
      return;
    }
    markRead.mutateAsync(notice.id).then(go, go);
  };

  const body = (() => {
    if (list.isLoading) return <LoadingState message={t("Loading notifications...")} />;
    if (list.isError) {
      return <p className="px-1 py-2 text-label text-muted-foreground">{t("Failed to load notifications")}</p>;
    }
    const items = list.data ?? [];
    if (items.length === 0) {
      return <p className="px-1 py-2 text-label text-muted-foreground">{t("No notifications")}</p>;
    }
    return items.map((notice) => (
      <Button
        key={notice.id}
        label={t(notice.title)}
        variant="ghost"
        width="100%"
        endContent={
          <span className="flex shrink-0 items-center gap-2 text-caption text-muted-foreground">
            {!notice.read && <Badge variant="info" label={t("Unread")} />}
            <span>{formatTime(notice.created_at)}</span>
          </span>
        }
        onClick={() => openNotification(notice)}
      />
    ));
  })();

  const panel = (
    <div className="flex w-80 max-w-[90vw] flex-col gap-1 p-2">
      <div className="flex items-center justify-between gap-2 px-1">
        <span className="text-label font-medium">{t("Notifications")}</span>
        <Button
          label={t("Mark all as read")}
          variant="ghost"
          size="sm"
          icon={<CheckCheck className="size-4" aria-hidden="true" />}
          isDisabled={count === 0 || markAll.isPending}
          onClick={() => markAll.mutate()}
        />
      </div>
      {body}
    </div>
  );

  const bellLabel = badge
    ? t("Notifications, {0} unread", badge)
    : t("Notifications");

  return (
    <Popover isOpen={open} onOpenChange={setOpen} content={panel}>
      {(triggerProps) => (
        <span className="relative inline-flex">
          <Button
            {...triggerProps}
            label={bellLabel}
            icon={<Bell className="size-4" aria-hidden="true" />}
            isIconOnly
            tooltip={t("Notifications")}
            variant="ghost"
            size="sm"
            className="shrink-0"
          />
          {badge && (
            <span className="pointer-events-none absolute -right-1 -top-1">
              <Badge variant="error" label={badge} />
            </span>
          )}
        </span>
      )}
    </Popover>
  );
}
