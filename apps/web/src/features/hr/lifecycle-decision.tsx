import { useState } from "react";
import { Link } from "react-router";
import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/alert";
import { EditorDialog } from "@/features/identity/shared";
import { Check, ExternalLink } from "lucide-react";
import { ack } from "./contract";
import {
  type Decision,
  type Employee,
  templateReceipt,
  versionOf,
} from "./lifecycle-contract";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import type { Actions } from "./runtime";

type Command = Exclude<Decision, { event: "request" }>;

export function DecisionEditor({
  api,
  record,
  decision,
  close,
  saved,
  stale,
}: {
  api: Actions;
  record: Employee;
  decision: Command;
  close: () => void;
  saved: () => void;
  stale: boolean;
}) {
  const { t } = useTranslation("hr");
  const [prepared, setPrepared] = useState(false);
  const { event } = decision;
  const preview = event === "preview";
  const template = event === "template";
  const plan = event === "plan" && decision.status === "probation";
  const change = "change" in decision ? decision.change : undefined;
  const mode = event === "plan" && !plan ? "waive" : event;
  const description = t("lifecycle.help." + mode, {
    name: record.name,
    date: change?.effectiveDate,
    kind:
      event === "template"
        ? t("roster.kinds." + decision.kind)
        : change
          ? t("roster.kinds." + change.kind)
          : "",
    task: event === "task" ? t("lifecycle.tasks." + decision.key) : "",
  });
  const form = useForm({
    resolver: zodResolver(
      z.object({
        value:
          event === "task"
            ? z.string().trim().min(1, "required")
            : z.string().trim(),
        reference:
          preview || template ? z.number().positive("required") : z.number(),
        probationDue: plan ? z.string().min(1, "required") : z.string(),
      }),
    ),
    defaultValues: {
      value: plan ? (record.probation.goals ?? "") : "",
      reference: 0,
      probationDue: plan ? record.probationDue : "",
    },
  });
  const submit = form.handleSubmit(({ value, reference, probationDue }) =>
    api.run(event, async (signal) => {
      if (decision.event === "template") {
        await api.request(
          "template",
          { kind: decision.kind, hrManagerId: reference },
          templateReceipt,
          signal,
          true,
        );
        setPrepared(true);
        return;
      }
      const input: Record<string, unknown> = versionOf(change ?? record);
      switch (decision.event) {
        case "plan":
          input.status = decision.status;
          if (plan) {
            input.probationDue = probationDue;
            input.goals = value;
          }
          break;
        case "task":
          input.key = decision.key;
          input.result = value;
          break;
        case "cancelChange":
          if (value) input.reason = value;
          break;
        case "preview":
          input.applicantDepartmentId = reference;
          break;
        case "submit":
          input.previewId = decision.change.approval.previewId;
          break;
      }
      await api.request(event, input, ack, signal, true);
      saved();
      await api.emit("reload");
    }),
  );
  const title = t("lifecycle.action." + mode);
  if (prepared)
    return (
      <EditorDialog
        open
        title={title}
        description={t("lifecycle.created")}
        onOpenChange={(open) => {
          if (!open) close();
        }}
      >
        {api.permissions.includes("approval.template.list") && (
          <Link
            to="/approval/templates"
            className="flex items-center gap-2 text-sm text-primary"
          >
            <ExternalLink size={16} />
            {t("intake.openTemplates")}
          </Link>
        )}
        <Button type="button" onClick={close}>
          <Check />
          {t("done")}
        </Button>
      </EditorDialog>
    );
  return (
    <LifecycleDialog
      api={api}
      title={title}
      description={description}
      action={
        template
          ? t("intake.createDraft")
          : plan
            ? t("lifecycle.savePlan")
            : title
      }
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={stale}
      danger={
        event === "cancelChange" ||
        (event === "apply" && change?.kind === "departure")
      }
    >
      {plan && (
        <FormField
          label={t("roster.dueDate")}
          error={form.formState.errors.probationDue?.message}
        >
          <Input type="date" required {...form.register("probationDue")} />
        </FormField>
      )}
      {(plan || event === "task" || event === "cancelChange") && (
        <FormField
          label={t(
            plan
              ? "lifecycle.goals"
              : event === "task"
                ? "lifecycle.result"
                : "reason",
          )}
          error={form.formState.errors.value?.message}
        >
          <Textarea
            rows={4}
            maxLength={plan ? 3000 : 1000}
            required={event === "task"}
            {...form.register("value")}
          />
        </FormField>
      )}
      {(template || preview) && (
        <Controller
          control={form.control}
          name="reference"
          render={({ field, fieldState }) => (
            <DirectoryField
              label={t(template ? "intake.hrManager" : "applicantDepartment")}
              api={api}
              id={field.value}
              source={template ? "accounts" : "assignments"}
              onChange={field.onChange}
              required
              invalid={!!fieldState.error}
            />
          )}
        />
      )}
      {event === "apply" && change?.kind !== "regularization" && (
        <Alert>{t("lifecycle.manual")}</Alert>
      )}
    </LifecycleDialog>
  );
}
