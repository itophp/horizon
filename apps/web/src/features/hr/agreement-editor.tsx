import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Alert } from "@/components/ui/alert";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import { ApprovalPreview } from "./lifecycle-preview";
import { templateReceipt, versionOf } from "./lifecycle-contract";
import type { AgreementDecision, AgreementEmployee } from "./agreement-model";
import { ack } from "./contract";
import type { Actions } from "./runtime";

export function AgreementEditor({
  api,
  employee,
  decision,
  stale,
  saved,
  close,
}: {
  api: Actions;
  employee: AgreementEmployee;
  decision: AgreementDecision;
  stale: boolean;
  saved: (message: string) => void;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const { event } = decision;
  const row = "row" in decision ? decision.row : undefined;
  const request = event === "request";
  const terms = request && decision.kind !== "terminate";
  const reference = event === "preview" || event === "template";
  const title = request
    ? t("agreement.kinds." + decision.kind)
    : t("agreement.permissions." + event);
  const field = (required: boolean) =>
    required ? z.string().trim().min(1, "required") : z.string().trim();
  const form = useForm({
    resolver: zodResolver(
      z.object({
        agreementNo: field(terms),
        category: field(terms),
        employer: field(terms),
        startDate: field(terms),
        endDate: field(false),
        note: field(false),
        effectiveDate: field(request),
        signedDate: field(event === "apply"),
        reference: reference ? z.number().positive("required") : z.number(),
      }),
    ),
    defaultValues: {
      agreementNo: row?.agreementNo ?? "",
      category: row?.category ?? "",
      employer: row?.employer ?? employee.employer ?? "",
      startDate: row?.startDate ?? "",
      endDate: row?.endDate ?? "",
      note: "",
      effectiveDate: "",
      signedDate: "",
      reference: 0,
    },
  });
  const submit = form.handleSubmit((v) =>
    api.run(event, async (signal) => {
      if (decision.event === "template") {
        await api.request(
          "template",
          { hrManagerId: v.reference },
          templateReceipt,
          signal,
          true,
        );
        saved("agreement.templateSaved");
        return;
      }
      let input: Record<string, unknown>;
      if (decision.event === "request") {
        input = {
          ...versionOf(employee),
          kind: decision.kind,
          effectiveDate: v.effectiveDate,
        };
        if (row) input.previousId = row.id;
        if (v.note) input.note = v.note;
        if (terms) {
          Object.assign(input, {
            agreementNo: v.agreementNo,
            category: v.category,
            employer: v.employer,
            startDate: v.startDate,
          });
          if (v.endDate) input.endDate = v.endDate;
        }
      } else {
        input = versionOf(decision.row);
        if (event === "preview") input.applicantDepartmentId = v.reference;
        if (event === "submit")
          input.previewId = decision.row.approval.previewId;
        if (event === "apply") input.signedDate = v.signedDate;
      }
      await api.request(event, input, ack, signal, true);
      saved("agreement.saved");
    }),
  );
  const textField = (
    key:
      | "agreementNo"
      | "category"
      | "employer"
      | "startDate"
      | "endDate"
      | "effectiveDate"
      | "signedDate",
  ) => (
    <FormField
      key={key}
      label={t("agreement." + key)}
      error={form.formState.errors[key]?.message}
    >
      <Input
        type={key.endsWith("Date") ? "date" : "text"}
        maxLength={255}
        required={key !== "endDate"}
        {...form.register(key)}
      />
    </FormField>
  );
  return (
    <LifecycleDialog
      api={api}
      title={title}
      description={t("agreement.target", {
        name: employee.name,
        number: row?.agreementNo ?? "",
      })}
      action={title}
      dirty={form.formState.isDirty}
      stale={stale}
      wide={terms || event === "submit"}
      danger={
        event === "cancel" || (event === "apply" && row?.kind === "terminate")
      }
      close={close}
      submit={submit}
    >
      {terms && (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            {textField("agreementNo")}
            {textField("category")}
            {textField("employer")}
            {textField("startDate")}
            {textField("endDate")}
            {textField("effectiveDate")}
          </div>
          <p className="text-sm text-muted-foreground">
            {t("agreement.termHelp")}
          </p>
        </>
      )}
      {request && !terms && textField("effectiveDate")}
      {request && (
        <FormField label={t("agreement.note")}>
          <Textarea maxLength={2000} rows={3} {...form.register("note")} />
        </FormField>
      )}
      {reference && (
        <Controller
          control={form.control}
          name="reference"
          render={({ field, fieldState }) => (
            <DirectoryField
              label={t(
                event === "template"
                  ? "intake.hrManager"
                  : "applicantDepartment",
              )}
              api={api}
              id={field.value}
              source={event === "template" ? "accounts" : "assignments"}
              onChange={field.onChange}
              required
              invalid={!!fieldState.error}
            />
          )}
        />
      )}
      {event === "apply" && textField("signedDate")}
      {event === "submit" && row && (
        <ApprovalPreview api={api} approval={row.approval} />
      )}
      <Alert>{t("agreement.help." + event)}</Alert>
    </LifecycleDialog>
  );
}
