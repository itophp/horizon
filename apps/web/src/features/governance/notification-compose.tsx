import { PageHeading } from "@/components/shared/page-heading";
import { useNavigate } from "react-router";
import { useTranslation } from "react-i18next";

import { useSession } from "@/features/identity/auth";
import { NoAccess } from "./shared";
import { NotificationComposer } from "./notification-composer";

export function NotificationComposePage() {
  const { t } = useTranslation("governance");
  const session = useSession();
  const navigate = useNavigate();
  if (!session.permissions.includes("notification.send")) return <NoAccess />;
  return (
    <>
      <PageHeading
        title={t("composeNotification")}
        parents={[{ label: t("notificationCenter"), to: "/notifications" }]}
      />
      <NotificationComposer
        onSent={() => navigate("/notifications?tab=sent", { replace: true })}
      />
    </>
  );
}
