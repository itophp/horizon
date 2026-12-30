import { EmptyDescription } from "@/components/ui/empty";
import { Badge } from "@/components/ui/badge";
import { PageHeading } from "@/components/shared/page-heading";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { NotificationMarkdown } from "./markdown";
import { Link, Navigate, useParams, useSearchParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Bell, Mail, PenLine } from "lucide-react";
import {
  notificationsMessage,
  notificationsSent,
  notificationsInbox,
  notificationsRead,
  notificationsDeliveries,
  notificationsRetry,
  notificationsTest,
} from "@/lib/capabilities";
import { useSession } from "@/features/identity/auth";
import {
  isTransientQueryError,
  pollingInterval,
  readQueryData,
} from "@/lib/query-state";
import {
  DataTable,
  ShortDate,
  ErrorBanner,
  Loading,
  type AdminColumn,
} from "@/features/identity/shared";
import type { DeliveryRecord } from "@/api/types";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { NoAccess, useGovKey, useGovTask } from "./shared";
import {
  NotificationMailCompose,
  NotificationMailOutbox,
} from "./notification-mail";
import { NotificationMailboxSettings } from "./notification-mailbox-settings";
import { useNotificationListsKey } from "./notification-keys";
function useInbox() {
  const pageActive = useWorkspaceActive();
  const { i18n } = useTranslation();
  return useQuery({
    queryKey: [...useNotificationListsKey(), i18n.resolvedLanguage, "inbox"],
    queryFn: ({ signal }) => notificationsInbox(signal),
    enabled: pageActive,
    refetchInterval: ({ state }) => pollingInterval(state.error, 15000),
    retry: false,
  });
}
export function NotificationsPage() {
  const { t } = useTranslation("governance");
  const session = useSession();
  const [params, setParams] = useSearchParams();
  // Tabs and actions are gated by the capability each one reads or submits.
  const canSend = session.permissions.includes("notification.send");
  const canReadSent = session.permissions.includes("notification.sent.read");
  const canWriteMail = session.permissions.includes(
    "notification.mailbox.send",
  );
  const canReadOutbox = session.permissions.includes(
    "notification.mailbox.delivery.list",
  );
  const canManageMail = session.permissions.includes(
    "notification.mailbox.list",
  );
  const canReadDeliveries =
    session.permissions.includes("notification.delivery.read") ||
    session.permissions.includes("notification.smtp.test");
  const tabs = [
    "inbox",
    ...(canReadSent ? ["sent"] : []),
    ...(canReadDeliveries ? ["deliveries"] : []),
    ...(canReadOutbox ? ["outbox"] : []),
    ...(canManageMail ? ["settings"] : []),
  ];
  const requested = params.get("tab");
  const tab = requested && tabs.includes(requested) ? requested : "inbox";
  const select = (name: string) =>
    setParams(name === "inbox" ? {} : { tab: name }, { replace: true });
  // 邮件中的历史链接仍是 ?message=<id>，统一跳转到独立的通知详情页。
  const legacyMessage = Number(params.get("message"));
  if (Number.isSafeInteger(legacyMessage) && legacyMessage > 0)
    return <Navigate to={`/notifications/${legacyMessage}`} replace />;
  if (requested === "write")
    return canWriteMail ? <NotificationMailCompose /> : <NoAccess />;
  return (
    <>
      <PageHeading title={t("notificationCenter")}>
        {canWriteMail && (
          <Link
            to="/notifications?tab=write"
            className={buttonVariants({ variant: "outline" })}
            data-slot="button"
          >
            <Mail aria-hidden="true" />
            {t("announcementMailbox.write")}
          </Link>
        )}
        {canSend && (
          <Link
            to="/notifications/compose"
            className={buttonVariants()}
            data-slot="button"
          >
            <PenLine size={16} aria-hidden="true" />
            {t("composeNotification")}
          </Link>
        )}
      </PageHeading>
      <Tabs value={tab} onValueChange={select}>
        <TabsList
          className="gov-tabs"
          variant="line"
          aria-label={t("notificationCenter")}
        >
          {tabs.map((name) => (
            <TabsTrigger key={name} value={name}>
              {t(`notificationTabs.${name}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="inbox">
          <InboxPanel />
        </TabsContent>
        {canReadSent && (
          <TabsContent value="sent">
            <SentPanel />
          </TabsContent>
        )}
        {canReadDeliveries && (
          <TabsContent value="deliveries">
            <DeliveryPanel />
          </TabsContent>
        )}
        {canReadOutbox && (
          <TabsContent value="outbox">
            <NotificationMailOutbox />
          </TabsContent>
        )}
        {canManageMail && (
          <TabsContent value="settings">
            <NotificationMailboxSettings />
          </TabsContent>
        )}
      </Tabs>
    </>
  );
}
function SentPanel() {
  const { t, i18n } = useTranslation("governance");
  const pageActive = useWorkspaceActive();
  const q = useQuery({
    queryKey: [
      ...useNotificationListsKey(),
      i18n.resolvedLanguage,
      "sent-notifications",
    ],
    queryFn: () => notificationsSent(),
    enabled: pageActive,
    retry: false,
  });
  return q.isPending ? (
    <Loading />
  ) : q.error ? (
    <ErrorBanner error={q.error} />
  ) : (
    <Card render={<section />} variant="flush" className="entity-card">
      {q.data?.status === 200 && q.data.data.length > 0 ? (
        q.data.data.map((n) => (
          <article className="gov-message gov-sent" key={n.id}>
            <div>
              <div className="gov-message-summary">
                <strong>{n.title}</strong>
                <p>{t("recipientCount", { count: n.recipientCount })}</p>
                <ShortDate value={n.createdAt} />
              </div>
              <Collapsible className="gov-message-content">
                <CollapsibleTrigger className="cursor-pointer text-left focus-visible:outline-2 focus-visible:outline-ring">
                  {t("viewContent")}
                </CollapsibleTrigger>
                <CollapsibleContent keepMounted>
                  <NotificationMarkdown
                    markdown={n.markdown}
                    attachments={n.attachments}
                  />
                </CollapsibleContent>
              </Collapsible>
            </div>
          </article>
        ))
      ) : (
        <EmptyDescription className="gov-empty">{t("empty")}</EmptyDescription>
      )}
    </Card>
  );
}
function InboxPanel() {
  const { t } = useTranslation("governance");
  const q = useInbox();
  const task = useGovTask();
  const rows = q.data?.status === 200 ? q.data.data : [];
  return (
    <Card render={<section />} variant="flush" className="entity-card">
      {q.isPending ? (
        <Loading />
      ) : q.error ? (
        <ErrorBanner error={q.error} />
      ) : rows.length === 0 ? (
        <EmptyDescription className="gov-empty">{t("empty")}</EmptyDescription>
      ) : (
        rows.map((n) => (
          <article
            key={n.id}
            className={`gov-message ${n.read ? "" : "is-unread"}`}
          >
            <Bell size={18} />
            <div>
              <Link
                className="gov-message-summary"
                to={`/notifications/${n.id}`}
              >
                <strong>
                  {n.event === "announcement" ? n.title : t(n.event)}
                </strong>
                <ShortDate value={n.createdAt} />
              </Link>
            </div>
            <Button
              variant="outline"
              disabled={n.read || task.isPending}
              onClick={() => task.mutate(() => notificationsRead(n.id))}
            >
              {t(n.read ? "read" : "markRead")}
            </Button>
          </article>
        ))
      )}
      {task.error && <ErrorBanner error={task.error} />}
    </Card>
  );
}
export function NotificationDetailPage() {
  const { t } = useTranslation("governance");
  const { id } = useParams();
  const active = useWorkspaceActive();
  const messageId = Number(id);
  const valid = Number.isSafeInteger(messageId) && messageId > 0;
  const task = useGovTask();
  const q = useQuery({
    queryKey: useGovKey("message", valid ? messageId : 0),
    queryFn: () => notificationsMessage(messageId),
    enabled: active && valid,
    retry: false,
  });
  const message = q.data?.status === 200 ? q.data.data : undefined;
  const subject = message
    ? message.event === "announcement"
      ? message.title
      : t(message.event)
    : t("notificationDetail");
  return (
    <>
      <PageHeading
        title={subject}
        parents={[{ label: t("notificationCenter"), to: "/notifications" }]}
      >
        {message && (
          <Button
            variant="outline"
            disabled={message.read || task.isPending}
            onClick={() => task.mutate(() => notificationsRead(message.id))}
          >
            {t(message.read ? "read" : "markRead")}
          </Button>
        )}
      </PageHeading>
      {!valid ? (
        <EmptyDescription className="gov-empty">{t("empty")}</EmptyDescription>
      ) : q.isPending ? (
        <Loading />
      ) : q.error ? (
        <ErrorBanner error={q.error} />
      ) : !message ? (
        <EmptyDescription className="gov-empty">{t("empty")}</EmptyDescription>
      ) : (
        <Card
          render={<section />}
          variant="flush"
          className="entity-card gov-message-detail"
        >
          <article className={`gov-message ${message.read ? "" : "is-unread"}`}>
            <Bell size={18} />
            <div>
              <p className="gov-message-meta">
                <Badge variant="outline" className="scope-badge">
                  {t(message.event)}
                </Badge>
                <ShortDate value={message.createdAt} />
              </p>
              {message.event === "announcement" ? (
                <NotificationMarkdown
                  markdown={message.markdown}
                  attachments={message.attachments}
                  messageId={message.id}
                />
              ) : (
                <p>
                  {t("messageText", {
                    name: message.applicantName,
                    department: message.departmentName,
                    id: message.requestId,
                  })}
                </p>
              )}
              {message.event !== "announcement" && (
                <Link to="/temporary-access">{t("goRequest")}</Link>
              )}
            </div>
          </article>
        </Card>
      )}
      {task.error && <ErrorBanner error={task.error} />}
    </>
  );
}
export function DeliveryPanel() {
  const { t, i18n } = useTranslation("governance");
  const session = useSession();
  const pageActive = useWorkspaceActive();
  const canRead = session.permissions.includes("notification.delivery.read");
  const canTest = session.permissions.includes("notification.smtp.test");
  const task = useGovTask();
  const q = useQuery({
    queryKey: [
      ...useNotificationListsKey(),
      i18n.resolvedLanguage,
      "deliveries",
    ],
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(client, queryKey, signal, () =>
        notificationsDeliveries(signal),
      ),
    enabled: pageActive && canRead,
    retry: false,
    refetchInterval: ({ state }) => pollingInterval(state.error, 15000),
  });
  const columns: AdminColumn<DeliveryRecord>[] = [
    {
      id: "title",
      header: t("notificationTitle"),
      cell: (r) => r.title || t("systemNotification"),
    },
    { id: "recipient", header: t("recipients"), cell: (r) => r.recipientName },
    {
      id: "channel",
      header: t("channel"),
      cell: (r) => t(`channels.${r.channel}`),
    },
    {
      id: "created",
      header: t("history"),
      cell: (r) => <ShortDate value={r.createdAt} />,
    },
    {
      id: "status",
      header: t("status"),
      cell: (r) => (
        <Badge variant="outline" className="scope-badge">
          {t(r.status)}
        </Badge>
      ),
    },
    { id: "attempts", header: t("attempts"), cell: (r) => r.attempts },
    {
      id: "error",
      header: t("errorCode"),
      cell: (r) =>
        r.errorCode
          ? t(`deliveryErrors.${r.errorCode}`, { defaultValue: t("failed") })
          : "—",
    },
    {
      id: "actions",
      header: t("retry"),
      cell: (r) =>
        session.permissions.includes("notification.delivery.retry") &&
        r.channel === "smtp" &&
        ["failed", "skipped"].includes(r.status) ? (
          <Button
            variant="outline"
            disabled={task.isPending || !!q.error}
            onClick={() => task.mutate(() => notificationsRetry(r.id))}
          >
            {t("retry")}
          </Button>
        ) : null,
    },
  ];
  if (!canRead && !canTest) return null;
  return (
    <Card
      render={<section />}
      variant="flush"
      className="entity-card gov-deliveries"
    >
      <header className="gov-card-heading">
        <h2>{t("deliveries")}</h2>
        <p>{t("smtpHint")}</p>
        {canTest && (
          <div className="heading-actions">
            <Button
              variant="outline"
              disabled={task.isPending}
              onClick={() =>
                task.mutate(() => notificationsTest({ send: false }))
              }
            >
              {t("smtpTest")}
            </Button>
            <Button
              variant="outline"
              disabled={task.isPending}
              onClick={() =>
                task.mutate(() => notificationsTest({ send: true }))
              }
            >
              {t("smtpSend")}
            </Button>
          </div>
        )}
      </header>
      {task.error && <ErrorBanner error={task.error} />}{" "}
      {task.isSuccess && (
        <EmptyDescription role="status" className="gov-empty">
          {t("testSent")}
        </EmptyDescription>
      )}
      {canRead && q.error && (
        <ErrorBanner
          error={q.error}
          onRetry={
            q.isFetching
              ? undefined
              : () => void q.refetch({ cancelRefetch: false })
          }
        />
      )}
      {canRead &&
        (!q.error ||
          (isTransientQueryError(q.error) && !!q.data?.data.length)) && (
          <DataTable
            loading={q.isPending}
            rows={q.data?.status === 200 ? q.data.data : []}
            columns={columns}
          />
        )}
    </Card>
  );
}
