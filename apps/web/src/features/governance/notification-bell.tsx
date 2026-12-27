import { useQuery } from "@tanstack/react-query";
import { Bell } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { notificationsUnreadCount } from "@/lib/capabilities";
import { pollingInterval, readQueryData } from "@/lib/query-state";
import { useNotificationListsKey } from "./notification-keys";

export function NotificationBell() {
  const { t } = useTranslation("governance");
  const q = useQuery({
    queryKey: [...useNotificationListsKey(), "unread-count"],
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(client, queryKey, signal, () =>
        notificationsUnreadCount(signal),
      ),
    refetchInterval: ({ state }) => pollingInterval(state.error, 15000),
    retry: false,
  });
  const count = q.data?.data.count ?? 0;
  return (
    <Link
      to="/notifications"
      className="console-icon-button gov-bell"
      aria-label={t("messages")}
    >
      <Bell size={18} />
      {count > 0 && <span>{count}</span>}
    </Link>
  );
}
