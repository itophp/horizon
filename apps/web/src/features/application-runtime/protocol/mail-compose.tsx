import { useContext, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { Send } from "lucide-react";
import { useTranslation } from "react-i18next";
import { MailComposeForm } from "@/components/shared/mail/compose-form";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/api/client/request";
import { mailAttachmentUpload, type MailboxOption } from "@/lib/capabilities";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "./component-registry";
import { useAIFormAdoption } from "./ai-feedback";
import { MailComposeAssistant } from "./mail-compose-assistant";
import { MailboxPicker } from "./mail-mailbox-picker";
import type { MailPreset } from "./mail-reply";

export function ComposePanel({
  data,
  preset,
  readOnly,
  events,
  emit,
}: ComponentRendererProps & { preset: MailPreset }) {
  const { t } = useTranslation("mail");
  const location = useLocation();
  const navigate = useNavigate();
  const permissions = useContext(PresentationPermissions);
  const mailboxes = (data as { items: MailboxOption[] } | null)?.items ?? [];
  const senders = mailboxes.filter(
    (item) => item.status === "active" && item.canSend,
  );
  const personal = senders.filter((item) => !item.shared);
  const requested = new URLSearchParams(location.search).get("mailboxId");
  const defaultMailbox =
    personal.find((item) => item.defaultSend) ?? personal[0];
  const initialSender =
    preset.mailboxId ??
    (requested ? Number(requested) : (defaultMailbox?.id ?? 0));
  const aiAdoption = useAIFormAdoption();
  const [queued, setQueued] = useState<number>();
  const canList = permissions.includes("mail.message.list");
  const canUpload =
    permissions.includes("mail.attachment.upload") &&
    permissions.includes("file.upload");
  const leave = () => {
    const back = preset.returnTo === "/mail/sent" ? "/mail/sent" : "/mail";
    navigate(
      canList
        ? back +
            (preset.mailboxId
              ? "?mailboxId=" + preset.mailboxId
              : location.search)
        : "/",
    );
  };
  if (queued)
    return (
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p role="status">{t("shared.queued")}</p>
        <Button
          type="button"
          onClick={() =>
            navigate("/mail/compose?mailboxId=" + queued, { replace: true })
          }
        >
          <Send />
          {t("compose.title")}
        </Button>
      </div>
    );
  return (
    <MailComposeForm
      readOnly={readOnly}
      preset={preset}
      senders={senders}
      initialSender={initialSender}
      leave={leave}
      upload={canUpload ? mailAttachmentUpload : undefined}
      senderField={(field) => (
        <MailboxPicker {...field} folder="compose" mailboxes={mailboxes} />
      )}
      assistant={
        events?.includes("suggest-draft")
          ? ({ form, values, html, insertBody }) => (
              <MailComposeAssistant
                emit={emit}
                disabled={form.formState.isSubmitting}
                values={values}
                html={html}
                getValue={(field) => form.getValues(field)}
                getHTML={() => form.getValues("html")}
                setValue={(field, value) =>
                  form.setValue(field, value, {
                    shouldDirty: true,
                    shouldValidate: true,
                  })
                }
                insertBody={(text) =>
                  insertBody(text, (value) =>
                    aiAdoption.recordAppliedValue("body", value),
                  )
                }
                onApplied={aiAdoption.add}
              />
            )
          : undefined
      }
      send={async (payload, sender, values) => {
        let submissionId: string | undefined;
        let failure: ApiError | undefined;
        const sent = await emit("submit", payload, {
          ephemeral: true,
          refreshProviders: (capability, input) =>
            (capability === "mail.delivery.list" ||
              (capability === "mail.message.list" &&
                input.folder === "sent")) &&
            (input.mailboxId
              ? Number(input.mailboxId) === sender.id
              : !sender.shared),
          onResult: (_data, reference) => {
            submissionId = reference?.invocationId;
          },
          onError: (code, cause) => {
            failure = cause ?? new ApiError(code, 400);
          },
        });
        if (!sent) throw failure ?? new ApiError("unavailable", 503);
        if (!sender.shared)
          aiAdoption.saved(submissionId, { ...values, body: values.html });
        if (!canList) setQueued(sender.id);
        else if (sender.shared) navigate("/mail/sent?mailboxId=" + sender.id);
        else await emit("sent");
      }}
    />
  );
}
