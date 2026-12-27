import type { ComposePreset } from "@/components/shared/mail/compose-form";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useLocation } from "react-router";
import { Alert } from "@/components/ui/alert";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import {
  runtimeRead,
  type MailboxOption,
  type MailMessage,
} from "@/lib/capabilities";
import { useWorkspaceActive } from "../workspace";
import { useMailScope } from "./mail-mailbox-picker";
import type { ComponentRendererProps } from "./component-registry";
import { ComposePanel } from "./mail-compose";

type Reply = "reply" | "all" | "forward";

export type MailPreset = ComposePreset & { returnTo?: "/mail" | "/mail/sent" };

export function prepareReply(
  record: MailMessage,
  action: Reply,
  ownAddress: string,
): MailPreset {
  const preset: MailPreset = {
    ...(record.shared && { mailboxId: record.mailboxId }),
    returnTo: record.folder === "sent" ? "/mail/sent" : "/mail",
    quote: record.bodyText ?? "",
  };
  const prefix = action === "forward" ? "Fwd:" : "Re:";
  preset.subject = record.subject.startsWith(prefix)
    ? record.subject
    : prefix + " " + record.subject;
  if (action === "forward") {
    if (!record.shared)
      preset.attachments = (record.attachments ?? []).map(
        ({ fileId, filename }) => ({ fileId, filename }),
      );
  } else if (action === "reply") {
    preset.to = record.from;
  } else {
    const others = (record.recipients ?? [])
      .filter(
        (item) =>
          (item.kind === "to" || item.kind === "cc") &&
          item.address !== ownAddress,
      )
      .map((item) => item.address);
    preset.to =
      record.from && record.from !== ownAddress
        ? record.from
        : (others.shift() ?? "");
    preset.cc = others.join(", ");
  }
  return preset;
}

// A shared reply stores only identifiers in history. Re-read the source with
// the current session before displaying a quote or reusing any recipient.
export function ComposeEntry(props: ComponentRendererProps) {
  const location = useLocation();
  const { t } = useTranslation("mail");
  const scope = useMailScope();
  const active = useWorkspaceActive();
  const state = (location.state ?? {}) as MailPreset & {
    sourceId?: number;
    action: Reply;
  };
  const sharedReply = state.sourceId !== undefined;
  const source = useQuery({
    enabled: active && sharedReply && !props.readOnly,
    queryKey: [...scope, "reply", state.sourceId],
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "mail.message.get",
        { id: state.sourceId },
        signal,
        "1.0.0",
      )) as MailMessage,
    retry: false,
    gcTime: 0,
  });
  if (!sharedReply)
    return <ComposePanel key={location.key} {...props} preset={state} />;
  if (props.readOnly) return null;
  if (source.isPending) return <Loading />;
  if (source.error)
    return (
      <ErrorBanner error={source.error} onRetry={() => void source.refetch()} />
    );
  const message = source.data;
  const sender = (props.data as { items: MailboxOption[] }).items.find(
    (box) => box.id === message.mailboxId && box.shared && box.canSend,
  );
  if (!sender || !message.shared || !message.canSend)
    return <Alert variant="destructive">{t("shared.unavailable")}</Alert>;
  return (
    <ComposePanel
      key={location.key}
      {...props}
      preset={prepareReply(message, state.action, sender.emailAddress)}
    />
  );
}
