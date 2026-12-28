import { useMemo, useState } from "react";
import { useNavigate, Link } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { PenLine } from "lucide-react";
import { PageHeading } from "@/components/shared/page-heading";
import { MailComposeForm } from "@/components/shared/mail/compose-form";
import { Badge } from "@/components/ui/badge";
import { Alert } from "@/components/ui/alert";
import { Card } from "@/components/ui/card";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { useSession } from "@/features/identity/auth";
import {
  DataTable,
  ErrorBanner,
  Loading,
  ShortDate,
  type AdminColumn,
} from "@/features/identity/shared";
import {
  notificationMailboxOptions,
  notificationMailboxSend,
  notificationMailboxUpload,
  notificationMailboxDeliveries,
  type MailDelivery,
} from "@/lib/capabilities";
import { useGovKey } from "./shared";
import { pollingInterval } from "@/lib/query-state";

export function NotificationMailCompose() {
  const { t } = useTranslation("governance");
  const { permissions, authorizationVersion } = useSession();
  const active = useWorkspaceActive();
  const navigate = useNavigate();
  const client = useQueryClient();
  const [queued, setQueued] = useState(false);
  const scope = [...useGovKey("notification-mailbox"), authorizationVersion];
  const options = useQuery({
    queryKey: [...scope, "options"],
    queryFn: ({ signal }) => notificationMailboxOptions(signal),
    enabled: active,
    retry: false,
  });
  const sender = options.data?.data.items[0];
  const canUpload =
    permissions.includes("notification.mailbox.attachment.upload") &&
    permissions.includes("file.upload");
  return (
    <>
      <PageHeading
        title={t("announcementMailbox.write")}
        parents={[{ label: t("notificationCenter"), to: "/notifications" }]}
      />
      {queued ? (
        <div className="flex flex-wrap items-center gap-3">
          <p role="status">{t("mail:shared.queued")}</p>
          <Button type="button" onClick={() => setQueued(false)}>
            <PenLine />
            {t("announcementMailbox.write")}
          </Button>
          {permissions.includes("notification.mailbox.delivery.list") && (
            <Link
              to="/notifications?tab=outbox"
              className={buttonVariants({ variant: "outline" })}
            >
              {t("notificationTabs.outbox")}
            </Link>
          )}
        </div>
      ) : options.isPending ? (
        <Loading />
      ) : options.error ? (
        <ErrorBanner
          error={options.error}
          onRetry={() => void options.refetch()}
        />
      ) : !sender ? (
        <Alert>{t("announcementMailbox.unavailable")}</Alert>
      ) : (
        <MailComposeForm
          senders={options.data.data.items}
          initialSender={sender.id}
          preset={{ mailboxId: sender.id }}
          senderField={({ selected }) => (
            <Input
              readOnly
              value={
                sender.id === selected
                  ? sender.emailAddress
                  : t("mail:shared.unavailable")
              }
            />
          )}
          upload={canUpload ? notificationMailboxUpload : undefined}
          leave={() => navigate("/notifications")}
          send={async (input) => {
            await notificationMailboxSend(input);
            setQueued(true);
            void client.invalidateQueries({ queryKey: scope });
          }}
        />
      )}
    </>
  );
}

export function NotificationMailOutbox() {
  const { t } = useTranslation("mail");
  const { authorizationVersion } = useSession();
  const active = useWorkspaceActive();
  const query = useQuery({
    queryKey: [
      ...useGovKey("notification-mailbox"),
      authorizationVersion,
      "outbox",
    ],
    queryFn: ({ signal }) => notificationMailboxDeliveries(signal),
    enabled: active,
    refetchInterval: ({ state }) => pollingInterval(state.error, 15000),
    retry: false,
  });
  const columns = useMemo<AdminColumn<MailDelivery>[]>(
    () => [
      {
        id: "subject",
        header: t("deliveries.subject"),
        cell: (r) => r.subject || t("message.noSubject"),
      },
      { id: "from", header: t("compose.from"), cell: (r) => r.from },
      {
        id: "status",
        header: t("deliveries.statusLabel"),
        cell: (r) => (
          <Badge variant="outline">{t("deliveries.status." + r.status)}</Badge>
        ),
      },
      {
        id: "attempts",
        header: t("deliveries.attempts"),
        cell: (r) => r.attempts,
      },
      {
        id: "created",
        header: t("deliveries.createdAt"),
        cell: (r) => <ShortDate value={r.createdAt} />,
      },
    ],
    [t],
  );
  return query.isPending ? (
    <Loading />
  ) : query.error ? (
    <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
  ) : (
    <Card render={<section />} variant="flush" className="entity-card">
      <DataTable
        columns={columns}
        rows={query.data.data.items}
        emptyMessage={t("deliveries.empty")}
      />
    </Card>
  );
}
