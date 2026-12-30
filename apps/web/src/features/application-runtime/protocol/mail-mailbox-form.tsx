import { useTranslation } from "react-i18next";
import { ApiError } from "@/api/client/request";
import {
  MailboxForm,
  MailCredentialForm,
} from "@/components/shared/mail/mailbox-forms";
import type { Mailbox } from "@/lib/capabilities";
import type { ComponentRendererProps } from "./component-registry";

type MailboxDialog =
  | { kind: "connect" }
  | { kind: "edit" | "smtp" | "pop3" | "receive"; record: Mailbox };

export function MailboxFormSlot({
  data,
  readOnly,
  emit,
}: ComponentRendererProps) {
  const { t } = useTranslation("mail");
  const dialog = data as MailboxDialog | null;
  if (readOnly || !dialog) return null;
  const close = () => {
    void emit("close");
  };
  const saved = async (feedback: "saved" | "verifyFailed") => {
    await emit("feedback", feedback);
    close();
    await emit("refresh");
  };
  const save = async (event: string, payload: Record<string, unknown>) => {
    let result: { status?: string } = {};
    let failure: ApiError | undefined;
    const ok = await emit(event, payload, {
      ephemeral: true,
      // The page's own management list is refreshed by its "refresh" event.
      refreshProviders: (capability) => capability === "mail.mailbox.options",
      onResult: (data) => {
        result = data as { status?: string };
      },
      onError: (code, cause) => {
        failure = cause ?? new ApiError(code, 400);
      },
    });
    if (!ok) throw failure ?? new ApiError("unavailable", 503);
    return result;
  };
  if (dialog.kind === "connect" || dialog.kind === "edit") {
    return (
      <MailboxForm
        mode="both"
        description={t(
          dialog.kind === "edit" ? "mailbox.editHelp" : "mailbox.autoHint",
        )}
        save={(input) =>
          save(dialog.kind === "edit" ? "update" : "connect", input)
        }
        mailbox={dialog.kind === "edit" ? dialog.record : undefined}
        onClose={close}
        onSaved={(verified) => void saved(verified ? "saved" : "verifyFailed")}
      />
    );
  }
  if (
    dialog.kind === "smtp" ||
    dialog.kind === "pop3" ||
    dialog.kind === "receive"
  ) {
    const receive = dialog.record.channels.find(
      (channel) => channel.direction === "receive",
    );
    const purpose =
      dialog.kind === "smtp"
        ? "smtp"
        : receive?.protocol === "imap"
          ? "imap"
          : "pop3";
    return (
      <MailCredentialForm
        save={(input) => save("replace", input)}
        mailbox={dialog.record}
        purpose={purpose}
        onClose={close}
        onSaved={() => void saved("saved")}
      />
    );
  }
  return null;
}
