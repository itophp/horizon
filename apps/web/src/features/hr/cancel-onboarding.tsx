import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Textarea } from "@/components/ui/textarea";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import type { Actions } from "./runtime";

export const cancellationTarget = ack.extend({ name: z.string() });
const cancellation = z.object({ reason: z.string().trim().min(1).max(1000) });

export function CancelOnboarding({
  api,
  target,
  close,
}: {
  api: Actions;
  target: z.infer<typeof cancellationTarget>;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(cancellation),
    defaultValues: { reason: "" },
  });
  const [{ id, revision, name }] = useState(target);
  const submit = form.handleSubmit(({ reason }) =>
    api.run("cancel", async (signal) => {
      await api.request("cancel", { id, revision, reason }, ack, signal, true);
      close();
      await api.emit("reload");
    }),
  );
  return (
    <LifecycleDialog
      title={t("cancel")}
      description={t("confirmHelp.cancel")}
      action={t("cancel")}
      danger
      api={api}
      dirty={form.formState.isDirty}
      stale={id !== target.id || revision !== target.revision}
      close={close}
      submit={submit}
    >
      <p className="font-medium wrap-anywhere">{name || t("unnamed")}</p>
      <FormField label={t("reason")}>
        <Textarea required maxLength={1000} {...form.register("reason")} />
      </FormField>
      {form.formState.errors.reason && (
        <p role="alert" className="text-sm text-destructive">
          {t("admin:validation.required")}
        </p>
      )}
    </LifecycleDialog>
  );
}
