import { FieldError } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { useId, useState, type ReactNode, type ReactElement } from "react";
import {
  Controller,
  useForm,
  useWatch,
  type UseFormReturn,
} from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Paperclip, Send, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { FormField } from "@/components/shared/form-field";
import { readFileBase64 } from "@/components/shared/read-file";
import { ErrorBanner } from "@/components/shared/feedback";
import { EditorDialog } from "@/components/shared/editor-dialog";
import type {
  mailAttachmentUpload,
  mailMessageSend,
  MailAddress,
  MailboxOption,
} from "@/lib/capabilities";
import { MailHtmlEditor } from "./mail-html-editor";

const composeSchema = z.object({
  mailboxId: z.number().int().positive(),
  to: z
    .string()
    .trim()
    .min(3, {
      error: (issue) => (issue.input === "" ? "required" : "recipientLength"),
    }),
  cc: z.string(),
  subject: z.string().trim().min(1, "required"),
  html: z.string().min(1, "required").max(100000, "bodyLimit"),
});
type ComposeForm = z.infer<typeof composeSchema>;
type ComposeAttachment = { fileId: number; filename: string };

function parseAddresses(value: string): MailAddress[] {
  return value
    .split(/[,;]/)
    .map((item) => item.trim())
    .filter(Boolean)
    .map((address) => ({ address }));
}

function quoteMarkup(value: string) {
  if (!value.trim()) return "";
  const text = value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replace(/\r?\n/g, "<br>");
  return `<blockquote>${text}</blockquote>`;
}

export type ComposePreset = {
  mailboxId?: number;
  to?: string;
  cc?: string;
  subject?: string;
  quote?: string;
  attachments?: ComposeAttachment[];
};

type ComposerProps = {
  readOnly?: boolean;
  senders: MailboxOption[];
  initialSender: number;
  preset?: ComposePreset;
  upload?: typeof mailAttachmentUpload;
  senderField: (args: {
    label: string;
    selected: number;
    disabled: boolean;
    onChange: (id: number) => void;
  }) => ReactElement<{ id?: string }>;
  assistant?: (args: {
    form: UseFormReturn<ComposeForm>;
    values: Pick<ComposeForm, "to" | "cc" | "subject">;
    html: string;
    insertBody: (text: string, onApplied: (value: string) => void) => void;
  }) => ReactNode;
  send: (
    input: Parameters<typeof mailMessageSend>[0],
    sender: MailboxOption,
    values: ComposeForm,
  ) => Promise<void>;
  leave: () => void;
};

export function MailComposeForm({
  readOnly = false,
  senders,
  initialSender,
  preset = {},
  upload,
  senderField,
  assistant,
  send,
  leave,
}: ComposerProps) {
  const { t } = useTranslation("mail");
  const bodyLabel = useId();
  const [draftKey, setDraftKey] = useState<{ payload: string; key: string }>();
  const form = useForm<ComposeForm>({
    resolver: zodResolver(composeSchema),
    defaultValues: {
      mailboxId: initialSender,
      to: preset.to ?? "",
      cc: preset.cc ?? "",
      subject: preset.subject ?? "",
      html: quoteMarkup(preset.quote ?? ""),
    },
  });
  const [to, cc, subject, html] = useWatch({
    control: form.control,
    name: ["to", "cc", "subject", "html"],
  });
  const [insertion, setInsertion] = useState<{
    text: string;
    onApplied: (value: string) => void;
  }>();
  const [error, setError] = useState<unknown>();
  const [attachments, setAttachments] = useState<ComposeAttachment[]>(
    preset.attachments ?? [],
  );
  const [uploading, setUploading] = useState(false);
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const mailboxId = useWatch({ control: form.control, name: "mailboxId" });
  const sender = senders.find((box) => box.id === mailboxId);
  const { errors, isSubmitting, isDirty } = form.formState;
  const submit = form.handleSubmit(async (values) => {
    if (
      readOnly ||
      uploading ||
      !sender ||
      (preset.mailboxId && preset.mailboxId !== values.mailboxId)
    )
      return;
    setError(undefined);
    const payload = {
      mailboxId: values.mailboxId,
      to: parseAddresses(values.to),
      cc: parseAddresses(values.cc),
      subject: values.subject,
      html: values.html,
      fileIds: attachments.map((attachment) => attachment.fileId),
    };
    const serialized = JSON.stringify(payload);
    const clientKey =
      draftKey?.payload === serialized ? draftKey.key : crypto.randomUUID();
    if (draftKey?.key !== clientKey)
      setDraftKey({ payload: serialized, key: clientKey });
    try {
      await send({ ...payload, clientKey }, sender, values);
    } catch (cause) {
      setError(cause);
    }
  });
  return (
    <form
      className="entity-form grid w-full max-w-5xl gap-4 rounded-xl border border-border bg-card p-4 sm:p-6"
      onSubmit={submit}
      noValidate
    >
      {!readOnly &&
        sender &&
        !sender.shared &&
        assistant?.({
          form,
          values: { to, cc, subject },
          html,
          insertBody: (text, onApplied) => setInsertion({ text, onApplied }),
        })}
      <fieldset disabled={readOnly || isSubmitting}>
        <div className="mail-compose-fields">
          <FormField label={t("compose.from")} wide>
            {senderField({
              label: t("compose.from"),
              selected: mailboxId,
              disabled:
                readOnly ||
                isSubmitting ||
                uploading ||
                Boolean(preset.mailboxId),
              onChange: (id) =>
                form.setValue("mailboxId", id, {
                  shouldDirty: true,
                  shouldValidate: true,
                }),
            })}
          </FormField>
          <FormField label={t("compose.to")} error={errors.to?.message}>
            <Input {...form.register("to")} />
          </FormField>
          <FormField label={t("compose.cc")} error={errors.cc?.message}>
            <Input {...form.register("cc")} />
          </FormField>
          <FormField
            label={t("compose.subject")}
            error={errors.subject?.message}
            wide
          >
            <Input {...form.register("subject")} />
          </FormField>
          <div className="editor-field field-wide">
            <span id={bodyLabel}>{t("compose.body")}</span>
            <Controller
              name="html"
              control={form.control}
              render={({ field }) => (
                <MailHtmlEditor
                  quote={preset.quote ?? ""}
                  html={field.value}
                  insertion={insertion}
                  readOnly={readOnly || isSubmitting}
                  labelledBy={bodyLabel}
                  errorId={errors.html ? `${bodyLabel}-error` : undefined}
                  onChange={field.onChange}
                  onBlur={field.onBlur}
                />
              )}
            />
            {errors.html && (
              <FieldError className="field-error" id={`${bodyLabel}-error`}>
                {t(
                  errors.html.message === "bodyLimit"
                    ? "compose.bodyLimit"
                    : "compose.bodyRequired",
                )}
              </FieldError>
            )}
          </div>
        </div>
      </fieldset>
      {attachments.length > 0 && (
        <ul className="grid gap-2">
          {attachments.map((attachment) => (
            <li
              key={attachment.fileId}
              className="flex min-w-0 items-center justify-between gap-2 text-sm"
            >
              <span className="break-all">{attachment.filename}</span>
              <Button
                type="button"
                variant="outline"
                disabled={readOnly || isSubmitting}
                onClick={() =>
                  setAttachments((current) =>
                    current.filter((item) => item.fileId !== attachment.fileId),
                  )
                }
              >
                <X />
                {t("compose.removeAttachment")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {error !== undefined && <ErrorBanner error={error} />}
      <div className="mail-compose-actions">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="submit"
            disabled={readOnly || isSubmitting || uploading || !sender}
          >
            {isSubmitting ? (
              <Spinner
                aria-hidden
                className="animate-spin motion-reduce:animate-none"
              />
            ) : (
              <Send />
            )}
            {t("compose.send")}
          </Button>
          {upload && (
            <label className="mail-attachment-picker">
              {uploading ? (
                <Spinner aria-hidden className="size-4 animate-spin" />
              ) : (
                <Paperclip className="size-4" />
              )}
              <span>{t("compose.attachments")}</span>
              <Input
                className="sr-only"
                type="file"
                multiple
                disabled={
                  readOnly ||
                  isSubmitting ||
                  uploading ||
                  !sender ||
                  attachments.length >= 20
                }
                onChange={async (event) => {
                  const files = Array.from(event.target.files ?? []).slice(
                    0,
                    20 - attachments.length,
                  );
                  event.target.value = "";
                  if (!files.length || !sender) return;
                  setUploading(true);
                  setError(undefined);
                  try {
                    const uploaded = await Promise.all(
                      files.map(async (file) =>
                        upload({
                          name: file.name,
                          mailboxId: sender.id,
                          content: await readFileBase64(file),
                        }),
                      ),
                    );
                    setAttachments((current) => [
                      ...current,
                      ...uploaded.map((item) => ({
                        fileId: item.data.id,
                        filename: item.data.name,
                      })),
                    ]);
                  } catch (error) {
                    setError(error);
                  } finally {
                    setUploading(false);
                  }
                }}
              />
            </label>
          )}
        </div>
        <Button
          type="button"
          variant="outline"
          disabled={isSubmitting || uploading}
          onClick={() => {
            if (
              isDirty ||
              attachments.length !== (preset.attachments?.length ?? 0)
            )
              setConfirmDiscard(true);
            else void leave();
          }}
        >
          <X />
          {t("compose.cancel")}
        </Button>
      </div>
      <EditorDialog
        open={confirmDiscard}
        onOpenChange={setConfirmDiscard}
        title={t("compose.discardTitle")}
        description={t("compose.discardHelp")}
      >
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            onClick={() => setConfirmDiscard(false)}
          >
            <X />
            {t("compose.keepEditing")}
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={() => void leave()}
          >
            <X />
            {t("compose.discard")}
          </Button>
        </div>
      </EditorDialog>
    </form>
  );
}
