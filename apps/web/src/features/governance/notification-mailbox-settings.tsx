import { useState, useMemo } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  Ban,
  Check,
  KeyRound,
  Link2,
  MailPlus,
  Pencil,
  RefreshCw,
  Unlink,
  X,
} from "lucide-react";
import {
  MailboxForm,
  MailCredentialForm,
} from "@/components/shared/mail/mailbox-forms";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { useSession } from "@/features/identity/auth";
import {
  DataTable,
  EditorDialog,
  ErrorBanner,
  Loading,
  RowActions,
  type AdminColumn,
} from "@/features/identity/shared";
import {
  notificationMailboxList,
  notificationMailboxOnboard,
  notificationMailboxUpdate,
  notificationMailboxCredential,
  notificationMailboxTest,
  notificationMailboxEnable,
  notificationMailboxDisable,
  notificationMailboxBind,
  type NotificationMailbox,
} from "@/lib/capabilities";
import { useGovKey, useGovTask } from "./shared";

type Command = "edit" | "password" | "bind" | "disable";
type Dialog =
  { kind: "connect" } | { kind: Command; mailbox: NotificationMailbox };

export function NotificationMailboxSettings() {
  const { t } = useTranslation("governance");
  const { permissions, authorizationVersion } = useSession();
  const active = useWorkspaceActive();
  const client = useQueryClient();
  const scope = [...useGovKey("notification-mailbox"), authorizationVersion];
  const query = useQuery({
    queryKey: [...scope, "settings"],
    queryFn: ({ signal }) => notificationMailboxList(signal),
    enabled: active,
    retry: false,
  });
  const [dialog, setDialog] = useState<Dialog>();
  const [feedback, setFeedback] = useState<string>();
  const { mutate, isPending, error, reset } = useGovTask();
  const close = () => {
    setDialog(undefined);
    reset();
  };
  const saved = (verified = true) => {
    close();
    setFeedback(verified ? "mail:mailbox.saved" : "mail:mailbox.verifyFailed");
    void client.invalidateQueries({ queryKey: scope });
  };
  const columns = useMemo<AdminColumn<NotificationMailbox>[]>(
    () => [
      {
        id: "name",
        header: t("mail:mailbox.name"),
        cell: (row) => <strong>{row.name}</strong>,
      },
      {
        id: "address",
        header: t("mail:mailbox.address"),
        cell: (row) => row.emailAddress,
      },
      {
        id: "status",
        header: t("mail:mailbox.statusLabel"),
        cell: (row) => (
          <Badge variant="outline">
            {t("announcementMailbox.status." + row.status)}
          </Badge>
        ),
      },
      {
        id: "bound",
        header: t("announcementMailbox.title"),
        cell: (row) => (
          <Badge variant={row.bound ? "secondary" : "outline"}>
            {t("announcementMailbox.binding." + row.bound)}
          </Badge>
        ),
      },
      {
        id: "actions",
        header: t("admin:fields.actions"),
        cell: (mailbox) => {
          if (isPending) return null;
          const actions = [];
          const open = (kind: Command) => {
            reset();
            setFeedback(undefined);
            setDialog({ kind, mailbox });
          };
          if (
            permissions.includes("notification.mailbox.bind") &&
            (mailbox.bound || mailbox.status === "active")
          )
            actions.push({
              label: t(
                mailbox.bound
                  ? "announcementMailbox.unbind"
                  : "announcementMailbox.bind",
              ),
              icon: mailbox.bound ? <Unlink /> : <Link2 />,
              onClick: () => open("bind"),
            });
          if (permissions.includes("notification.mailbox.update"))
            actions.push({
              label: t("mail:mailbox.edit"),
              icon: <Pencil />,
              onClick: () => open("edit"),
            });
          if (permissions.includes("notification.mailbox.credential.replace"))
            actions.push({
              label: t("mail:mailbox.newSmtpPassword"),
              icon: <KeyRound />,
              onClick: () => open("password"),
            });
          if (permissions.includes("notification.mailbox.connection.test"))
            actions.push({
              label: t("mail:mailbox.test"),
              icon: <RefreshCw />,
              onClick: () => {
                setFeedback(undefined);
                mutate(
                  async () => {
                    const { data } = await notificationMailboxTest(mailbox.id);
                    return data.status;
                  },
                  {
                    onSuccess: (status) =>
                      setFeedback(
                        status === "ok"
                          ? "mail:mailbox.tested"
                          : "mail:mailbox.testFailed",
                      ),
                  },
                );
              },
            });
          if (
            permissions.includes("notification.mailbox.enable") &&
            mailbox.status === "disabled"
          )
            actions.push({
              label: t("mail:mailbox.enable"),
              icon: <Check />,
              onClick: () => {
                setFeedback(undefined);
                mutate(() => notificationMailboxEnable(mailbox.id), {
                  onSuccess: () => setFeedback("mail:mailbox.saved"),
                });
              },
            });
          if (
            permissions.includes("notification.mailbox.disable") &&
            mailbox.status === "active"
          )
            actions.push({
              label: t("mail:mailbox.disable"),
              icon: <Ban />,
              danger: true,
              onClick: () => open("disable"),
            });
          return <RowActions actions={actions} />;
        },
      },
    ],
    [t, permissions, isPending, mutate, reset],
  );

  const confirm =
    dialog && (dialog.kind === "disable" || dialog.kind === "bind")
      ? dialog
      : undefined;
  const removing = confirm?.kind === "disable";
  const linked = confirm?.mailbox.bound;
  const title = t(
    removing
      ? "mail:mailbox.disable"
      : linked
        ? "announcementMailbox.unbind"
        : "announcementMailbox.bind",
  );
  return (
    <Card render={<section />} variant="flush" className="entity-card">
      <header className="gov-card-heading flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h2>{t("announcementMailbox.title")}</h2>
          <p className="text-sm text-muted-foreground">
            {t("announcementMailbox.help")}
          </p>
        </div>
        {permissions.includes("notification.mailbox.onboard") && (
          <Button
            type="button"
            disabled={isPending}
            onClick={() => {
              reset();
              setFeedback(undefined);
              setDialog({ kind: "connect" });
            }}
          >
            <MailPlus />
            {t("mail:mailbox.connect")}
          </Button>
        )}
      </header>
      {feedback && (
        <p role="status" className="px-4 text-sm">
          {t(feedback)}
        </p>
      )}
      {error && !confirm && <ErrorBanner error={error} />}
      {isPending && <Loading />}
      {query.isPending ? (
        <Loading />
      ) : query.error ? (
        <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <DataTable
          columns={columns}
          rows={query.data.data.items}
          emptyMessage={t("mail:mailbox.empty")}
        />
      )}
      {(dialog?.kind === "connect" || dialog?.kind === "edit") && (
        <MailboxForm
          mode="send"
          description={t(
            dialog.kind === "connect"
              ? "announcementMailbox.connectHelp"
              : "announcementMailbox.editHelp",
          )}
          mailbox={dialog.kind === "edit" ? dialog.mailbox : undefined}
          save={async (input) =>
            (
              await (dialog.kind === "edit"
                ? notificationMailboxUpdate(input)
                : notificationMailboxOnboard(input))
            ).data
          }
          onClose={close}
          onSaved={saved}
        />
      )}
      {dialog?.kind === "password" && (
        <MailCredentialForm
          mailbox={dialog.mailbox}
          purpose="smtp"
          onClose={close}
          save={notificationMailboxCredential}
          onSaved={saved}
        />
      )}
      {confirm && (
        <EditorDialog
          open
          title={title}
          description={t(
            removing
              ? "announcementMailbox.disableHelp"
              : linked
                ? "announcementMailbox.unbindHelp"
                : "announcementMailbox.bindHelp",
            { address: confirm.mailbox.emailAddress },
          )}
          onOpenChange={(open) => {
            if (!open && !isPending) close();
          }}
        >
          {error && <ErrorBanner error={error} />}
          <div className="form-actions">
            <Button
              type="button"
              disabled={isPending}
              variant="outline"
              onClick={close}
            >
              <X />
              {t("admin:actions.cancel")}
            </Button>
            <Button
              type="button"
              disabled={isPending}
              variant={removing || linked ? "destructive" : "default"}
              onClick={() => {
                mutate(
                  () =>
                    removing
                      ? notificationMailboxDisable(confirm.mailbox.id)
                      : notificationMailboxBind(confirm.mailbox.id, !linked),
                  {
                    onSuccess: () => {
                      setDialog(undefined);
                      setFeedback("mail:mailbox.saved");
                    },
                  },
                );
              }}
            >
              <Check />
              {title}
            </Button>
          </div>
        </EditorDialog>
      )}
    </Card>
  );
}
