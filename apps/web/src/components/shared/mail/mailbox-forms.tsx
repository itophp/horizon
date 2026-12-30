import { Spinner } from "@/components/ui/spinner";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Check, MailPlus, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ErrorBanner } from "@/components/shared/feedback";
import { EditorDialog } from "@/components/shared/editor-dialog";
import type { Mailbox } from "@/lib/capabilities";
import {
  MailConnectionFields,
  mailboxSchema,
  serverSettings,
} from "./mail-connection-fields";

const passwordRule = z.string().min(1, "required");
const credentialSchema = z.object({ password: passwordRule });

function MailDialogActions({
  busy,
  label,
  connect,
  onClose,
}: {
  busy: boolean;
  label: string;
  connect?: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation("admin");
  const Icon = connect ? MailPlus : Check;
  return (
    <div className="form-actions">
      <Button type="button" variant="outline" disabled={busy} onClick={onClose}>
        <X />
        {t("actions.cancel")}
      </Button>
      <Button type="submit" disabled={busy}>
        {busy ? (
          <Spinner
            aria-hidden
            className="animate-spin motion-reduce:animate-none"
          />
        ) : (
          <Icon />
        )}
        {label}
      </Button>
    </div>
  );
}

export function MailboxForm({
  save,
  mailbox,
  mode,
  description,
  onClose,
  onSaved,
}: {
  save: (input: Record<string, unknown>) => Promise<{ status?: string }>;
  mailbox?: Mailbox;
  mode: "send" | "both";
  description: string;
  onClose: () => void;
  onSaved: (verified: boolean) => void;
}) {
  const { t } = useTranslation("mail");
  const [error, setError] = useState<unknown>();
  const schema = mailbox
    ? mailboxSchema
    : mailboxSchema.extend({ password: passwordRule });

  const form = useForm<z.infer<typeof mailboxSchema>>({
    resolver: zodResolver(
      mode === "send"
        ? schema.extend({
            receiveHost: z.string(),
            receivePort: z.union([z.number(), z.nan()]),
          })
        : schema,
    ),
    defaultValues: {
      name: mailbox?.name ?? "",
      emailAddress: mailbox?.emailAddress ?? "",
      ...serverSettings(mailbox),
      password: "",
    },
  });
  const { errors, isSubmitting } = form.formState;
  const submit = form.handleSubmit(async ({ password, ...values }) => {
    setError(undefined);
    const fields =
      mode === "send"
        ? {
            name: values.name,
            emailAddress: values.emailAddress,
            smtpHost: values.smtpHost,
            smtpPort: values.smtpPort,
            smtpTls: values.smtpTls,
            smtpUsername: values.smtpUsername,
          }
        : values;
    const payload = mailbox
      ? {
          ...fields,
          id: mailbox.id,
          revision: mailbox.revision,
          ...(mode === "both" && { defaultSend: mailbox.defaultSend }),
        }
      : { ...fields, password, ...(mode === "send" && { mode }) };
    try {
      const result = await save(payload);
      onSaved(Boolean(mailbox) || result.status === "active");
    } catch (cause) {
      setError(cause);
    }
  });
  return (
    <EditorDialog
      open
      title={t(mailbox ? "mailbox.edit" : "mailbox.connect")}
      description={description}
      onOpenChange={(open) => {
        if (!open && !isSubmitting) onClose();
      }}
    >
      <form className="entity-form" onSubmit={submit} noValidate>
        <fieldset className="grid gap-5" disabled={isSubmitting}>
          <div className="editor-grid">
            <FormField label={t("mailbox.name")} error={errors.name?.message}>
              <Input maxLength={120} {...form.register("name")} />
            </FormField>
            <FormField
              label={t("mailbox.address")}
              error={errors.emailAddress?.message}
            >
              <Input
                type="email"
                readOnly={mode === "send" && Boolean(mailbox)}
                autoComplete="email"
                maxLength={254}
                {...form.register("emailAddress")}
              />
            </FormField>
            {!mailbox && (
              <FormField
                label={t("mailbox.password")}
                error={errors.password?.message}
                wide
              >
                <Input
                  type="password"
                  autoComplete="new-password"
                  maxLength={4096}
                  {...form.register("password")}
                />
              </FormField>
            )}
          </div>
          <MailConnectionFields form={form} connecting={!mailbox} mode={mode} />
        </fieldset>
        {error !== undefined && <ErrorBanner error={error} />}
        <MailDialogActions
          busy={isSubmitting}
          label={t(mailbox ? "mailbox.save" : "mailbox.connect")}
          connect={!mailbox}
          onClose={onClose}
        />
      </form>
    </EditorDialog>
  );
}

export function MailCredentialForm({
  save,
  mailbox,
  purpose,
  onClose,
  onSaved,
}: {
  save: (input: {
    mailboxId: number;
    purpose: "smtp" | "pop3" | "imap";
    password: string;
  }) => Promise<unknown>;
  mailbox: Mailbox;
  purpose: "smtp" | "pop3" | "imap";
  onClose: () => void;
  onSaved: () => void;
}) {
  const { t } = useTranslation("mail");
  const [error, setError] = useState<unknown>();
  const form = useForm<z.infer<typeof credentialSchema>>({
    resolver: zodResolver(credentialSchema),
    defaultValues: { password: "" },
  });
  const { errors, isSubmitting } = form.formState;
  const label = t(
    purpose === "smtp"
      ? "mailbox.newSmtpPassword"
      : "mailbox.newReceivePassword",
  );
  const submit = form.handleSubmit(async ({ password }) => {
    setError(undefined);
    try {
      await save({ mailboxId: mailbox.id, purpose, password });
      onSaved();
    } catch (cause) {
      setError(cause);
    }
  });
  return (
    <EditorDialog
      open
      title={label}
      description={mailbox.emailAddress}
      onOpenChange={(open) => {
        if (!open && !isSubmitting) onClose();
      }}
    >
      <form className="entity-form" noValidate onSubmit={submit}>
        <FormField label={label} error={errors.password?.message}>
          <Input
            type="password"
            autoComplete="new-password"
            maxLength={4096}
            disabled={isSubmitting}
            {...form.register("password")}
          />
        </FormField>
        {error !== undefined && <ErrorBanner error={error} />}
        <MailDialogActions
          busy={isSubmitting}
          label={t("mailbox.saveCredential")}
          onClose={onClose}
        />
      </form>
    </EditorDialog>
  );
}
