import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { ack } from "./contract";
import {
  assignmentFields,
  type Employee,
  type Kind,
  versionOf,
} from "./lifecycle-contract";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import { CatalogPicker } from "./catalog-picker";
import type { Actions } from "./runtime";

const choice = z.object({ id: z.number(), name: z.string().trim() });
const requestFields = z.object({
  effectiveDate: z.string().min(1, "required"),
  lastWorkingDay: z.string(),
  type: z.string().trim(),
  reason: z.string().trim(),
  departmentId: z.number(),
  supervisorId: z.number(),
  job: choice,
  grade: choice,
  workplace: z.string().trim(),
  employment: z.string().trim(),
  category: z.string().trim(),
  employer: z.string().trim(),
});

export function RequestEditor({
  record,
  kind,
  api,
  close,
  saved,
  stale,
}: {
  record: Employee;
  kind: Kind;
  api: Actions;
  close: () => void;
  saved: () => void;
  stale: boolean;
}) {
  const { t } = useTranslation("hr");
  const transfer = kind === "transfer";
  const { assignment } = record;
  const canSelect = api.can("options", "hr.directory.options");
  const form = useForm({
    resolver: zodResolver(requestFields),
    defaultValues: {
      effectiveDate: kind === "regularization" ? record.probationDue : "",
      lastWorkingDay: "",
      type: "",
      reason: "",
      departmentId: 0,
      supervisorId: 0,
      job: { id: 0, name: "" },
      grade: { id: 0, name: "" },
      workplace: "",
      employment: "",
      category: "",
      employer: "",
    },
  });

  const submit = form.handleSubmit((input) => {
    const payload: Record<string, unknown> = {
      ...versionOf(record),
      kind,
      effectiveDate: input.effectiveDate,
    };
    if (input.reason) payload.reason = input.reason;
    if (kind === "departure" && input.lastWorkingDay)
      payload.lastWorkingDay = input.lastWorkingDay;
    if (input.type) payload.type = input.type;
    if (transfer) {
      const changes: Record<string, string | number> = {};
      for (const key of [
        "departmentId",
        "supervisorId",
        ...assignmentFields,
      ] as const) {
        if (key === "job" || key === "grade") {
          const { id, name } = input[key];
          const reference = key === "job" ? "jobId" : "gradeId";
          if (
            name &&
            (name !== assignment[key] || id !== (assignment[reference] ?? 0))
          ) {
            changes[key] = name;
            if (id) changes[reference] = id;
          }
          continue;
        }
        const value = input[key];
        if (value && value !== assignment[key]) changes[key] = value;
      }
      if (!Object.keys(changes).length) {
        form.setError("root", { message: "unchanged" });
        return;
      }
      payload.assignment = changes;
    }
    return api.run("request", async (signal) => {
      await api.request("request", payload, ack, signal, true);
      saved();
      await api.emit("reload");
    });
  });
  function current(field: string, value?: string) {
    return t("lifecycle.proposed", { field, value: value || t("emptyField") });
  }
  return (
    <LifecycleDialog
      title={t("lifecycle.start." + kind)}
      description={t("lifecycle.requestHelp." + kind, { name: record.name })}
      action={t("lifecycle.newDraft")}
      wide={transfer}
      api={api}
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={stale}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {kind === "departure" && (
          <FormField label={t("departure.lastWorkingDay")}>
            <Input type="date" {...form.register("lastWorkingDay")} />
          </FormField>
        )}
        <FormField
          label={t(
            kind === "departure" ? "lifecycle.lastDay" : "roster.effective",
          )}
          error={form.formState.errors.effectiveDate?.message}
        >
          <Input type="date" required {...form.register("effectiveDate")} />
        </FormField>
        {kind === "departure" && (
          <p className="text-sm text-muted-foreground sm:col-span-2">
            {t("departure.dateHint")}
          </p>
        )}
        {kind !== "regularization" && (
          <FormField label={t("lifecycle.type." + kind)}>
            <Input
              maxLength={100}
              placeholder={t("lifecycle.kindHint." + kind)}
              {...form.register("type")}
            />
          </FormField>
        )}
      </div>
      {kind !== "regularization" && (
        <p className="text-sm text-muted-foreground">
          {t("lifecycle.sentType")}
        </p>
      )}
      {transfer && (
        <>
          <div className="grid min-w-0 gap-4 sm:grid-cols-2">
            {canSelect &&
              (["departmentId", "supervisorId"] as const).map((name) => (
                <Controller
                  key={name}
                  control={form.control}
                  name={name}
                  render={({ field }) => (
                    <DirectoryField
                      api={api}
                      id={field.value}
                      onChange={field.onChange}
                      source={
                        name === "departmentId" ? "departments" : "accounts"
                      }
                      label={
                        name === "departmentId"
                          ? current(t("fields.department"), record.department)
                          : current(t("fields.supervisorId"), record.supervisor)
                      }
                    />
                  )}
                />
              ))}
            {assignmentFields.map((name) => {
              const label = current(
                t("lifecycle.assignment." + name),
                assignment[name],
              );
              if (name === "job" || name === "grade")
                return (
                  <Controller
                    key={name}
                    control={form.control}
                    name={name}
                    render={({ field }) => (
                      <CatalogPicker
                        api={api}
                        kind={name}
                        label={label}
                        disabled={!!api.busy}
                        value={field.value}
                        onChange={field.onChange}
                      />
                    )}
                  />
                );
              return (
                <FormField key={name} label={label}>
                  <Input
                    maxLength={255}
                    {...form.register(name)}
                    autoComplete="off"
                  />
                </FormField>
              );
            })}
          </div>
          {form.formState.errors.root && (
            <p role="alert" className="text-sm text-destructive">
              {t("lifecycle.unchanged")}
            </p>
          )}
        </>
      )}
      <FormField label={t("reason")}>
        <Textarea rows={3} maxLength={1000} {...form.register("reason")} />
      </FormField>
    </LifecycleDialog>
  );
}
