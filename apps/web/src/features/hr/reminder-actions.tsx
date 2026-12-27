import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import { Bell, ChevronRight, Inbox, Send } from "lucide-react";
import { z } from "zod";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";
import { LifecycleDialog } from "./lifecycle-dialog";
export { ExpiryEditor } from "./reminder-expiry";

const state = z.enum([
  "available",
  "awaiting",
  "closed",
  "cancelled",
  "sending",
  "submitted",
  "failed",
  "unknown",
]);
const summary = z.object({ total: z.number(), today: z.string() });
const reminder = summary.extend({
  recipients: z.array(
    z.object({
      recipient: z.number(),
      approvalId: z.number().optional(),
      owner: z.string(),
      count: z.number(),
      inbox: state,
      wecom: state,
    }),
  ),
});
const receipt = z.object({
  id: z.string(),
  state: z.enum(["submitted", "awaiting"]),
});
type Channel = "inbox" | "wecom";

function Summary({ runtime }: { runtime: RuntimeProps }) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const visible =
    api.can("summary", "hr.reminder.list") && runtime.events?.includes("open");
  const result = useQuery({
    queryKey: ["hr-reminder-summary", useScopeKey()],
    enabled: visible,
    retry: false,
    queryFn: ({ signal }) => api.request("summary", {}, summary, signal),
  });
  if (!visible) return null;
  if (result.error)
    return (
      <ErrorBanner error={result.error} onRetry={() => void result.refetch()} />
    );
  return (
    <Button
      type="button"
      variant="outline"
      onClick={() => void api.emit("open")}
    >
      <Bell aria-hidden />
      {result.data
        ? t("reminders.summary", { items: result.data.total })
        : t("reminders.title")}
      <ChevronRight aria-hidden />
    </Button>
  );
}

export function ReminderActions(runtime: RuntimeProps) {
  const identity = useScopeKey();
  const { t } = useTranslation("hr");
  if (runtime.props.summary) return <Summary runtime={runtime} />;
  if (!runtime.data) return <Loading />;
  const result = reminder.safeParse(runtime.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return (
    <Delivery
      key={identity + result.data.today}
      data={result.data}
      runtime={runtime}
    />
  );
}

function Delivery({
  data,
  runtime,
}: {
  data: z.infer<typeof reminder>;
  runtime: RuntimeProps;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [selected, setSelected] = useState<string>();
  const [dialog, setDialog] = useState<{
    channel: Channel;
    recipient: number;
  }>();
  const [submitted, setSubmitted] = useState<{
    channel: Channel;
    recipient: number;
  }>();
  const owner =
    data.recipients.find((r) => String(r.recipient) === selected) ??
    data.recipients[0];
  const display = (item: typeof owner) =>
    t("reminders.option", {
      owner: item.owner || t("reminders.unnamed"),
      id: item.recipient,
      items: item.count,
    });
  const ready = (channel: Channel) =>
    owner &&
    ["available", "failed"].includes(owner[channel]) &&
    !(
      submitted?.channel === channel && submitted.recipient === owner.recipient
    );
  const canSend = api.can("send", "hr.reminder.send");
  const approval = owner?.approvalId;
  function decide(approve: boolean) {
    if (!approval) return;
    void api.run("decide", async (signal) => {
      // Runtime system actions handle approval errors and refresh their providers.
      await api.emit("decide", { id: approval, approve }, { signal });
    });
  }
  const channels: Channel[] = api.permissions.includes("notification.send")
    ? ["inbox", "wecom"]
    : ["wecom"];
  const close = () => {
    setDialog(undefined);
    api.clear();
  };
  return (
    <section aria-label={t("reminders.send")} className="grid gap-2">
      <p className="text-sm text-muted-foreground">
        {t("reminders.today", { date: data.today, items: data.total })}
      </p>
      {owner && canSend && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <ChoiceSelect
              aria-label={t("owner")}
              className="max-w-full"
              disabled={!!api.busy}
              value={String(owner.recipient)}
              onChange={setSelected}
              options={data.recipients.map((r) => ({
                value: String(r.recipient),
                label: display(r),
              }))}
            />
            {channels.map((channel) => (
              <div key={channel} className="flex items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  disabled={!!api.busy || !ready(channel)}
                  onClick={() =>
                    setDialog({ channel, recipient: owner.recipient })
                  }
                >
                  {channel === "inbox" ? (
                    <Inbox aria-hidden />
                  ) : (
                    <Send aria-hidden />
                  )}
                  {t("reminders.channels." + channel)}
                </Button>
                {owner[channel] !== "available" && (
                  <span className="text-sm text-muted-foreground">
                    {t("reminders.status." + owner[channel])}
                  </span>
                )}
              </div>
            ))}
          </div>
          {approval &&
            owner.inbox === "awaiting" &&
            api.can("decide", "notification.send") && (
              <div className="grid gap-2 rounded-md border p-3">
                <p className="text-sm">
                  {t("reminders.confirmInbox", {
                    owner: display(owner),
                    day: data.today,
                  })}
                </p>
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    disabled={!!api.busy || runtime.dataRefreshing}
                    onClick={() => decide(true)}
                  >
                    {t("reminders.approve")}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    disabled={!!api.busy || runtime.dataRefreshing}
                    onClick={() => decide(false)}
                  >
                    {t("reminders.reject")}
                  </Button>
                </div>
              </div>
            )}
          {submitted?.recipient === owner.recipient && (
            <span role="status" className="text-sm">
              {t("reminders.success", {
                channel: t("reminders.channels." + submitted.channel),
              })}
            </span>
          )}
          {dialog && (
            <LifecycleDialog
              title={t("reminders.send")}
              description={t("reminders.confirm", {
                owner: display(owner),
                channel: t("reminders.channels." + dialog.channel),
              })}
              action={t("reminders.channels." + dialog.channel)}
              api={api}
              dirty={false}
              stale={
                owner.recipient !== dialog.recipient || !ready(dialog.channel)
              }
              close={close}
              submit={(event) => {
                event.preventDefault();
                void api.run("send", async (signal) => {
                  try {
                    const result = await api.request(
                      "send",
                      { ...dialog, day: data.today },
                      receipt,
                      signal,
                      true,
                    );
                    setSubmitted(
                      result.state === "submitted" ? dialog : undefined,
                    );
                    close();
                  } finally {
                    if (!signal.aborted) await api.emit("reload");
                  }
                });
              }}
            >
              <p className="text-sm text-muted-foreground">
                {t(
                  dialog.channel === "inbox"
                    ? "reminders.gate"
                    : "reminders.policy",
                )}
              </p>
            </LifecycleDialog>
          )}
        </>
      )}
    </section>
  );
}
