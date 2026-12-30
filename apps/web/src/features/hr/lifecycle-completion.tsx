import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { CatalogPicker } from "./catalog-picker";
import { ack } from "./contract";
import { type Employee, versionOf } from "./lifecycle-contract";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import type { Actions } from "./runtime";

const completion = z.object({
  actualDate: z.string().min(1, "required"),
  departmentId: z.number().positive("required"),
  supervisorId: z.number().positive("required"),
  job: z.object({ id: z.number(), name: z.string().trim().min(1, "required") }),
  employment: z.string().trim().min(1, "required"),
});

export function CompletionEditor({
  record,
  api,
  close,
  saved,
  stale,
}: {
  record: Employee;
  api: Actions;
  close: () => void;
  saved: () => void;
  stale: boolean;
}) {
  const { t } = useTranslation("hr");
  const current = record.assignment;
  const form = useForm({
    resolver: zodResolver(completion),
    defaultValues: {
      actualDate: "",
      departmentId: current.departmentId ?? 0,
      supervisorId: current.supervisorId ?? 0,
      job: { id: current.jobId ?? 0, name: current.job ?? "" },
      employment: current.employment ?? "",
    },
  });
  const submit = form.handleSubmit((input) => {
    const assignment: Record<string, string | number> = {};
    for (const key of ["departmentId", "supervisorId", "employment"] as const) {
      if (!current[key]) assignment[key] = input[key];
    }
    if (!current.job) {
      assignment.job = input.job.name;
      if (input.job.id) assignment.jobId = input.job.id;
    }
    return api.run("complete", async (signal) => {
      await api.request(
        "complete",
        { ...versionOf(record), actualDate: input.actualDate, assignment },
        ack,
        signal,
        true,
      );
      saved();
      await api.emit("reload");
    });
  });
  const { errors } = form.formState;
  return (
    <LifecycleDialog
      title={t("staff.complete")}
      description={t("staff.completeHelp", { name: record.name })}
      action={t("save")}
      api={api}
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={stale}
    >
      <FormField label={t("actualDate")} error={errors.actualDate?.message}>
        <Input type="date" required {...form.register("actualDate")} />
      </FormField>
      {(["departmentId", "supervisorId"] as const).map((name) =>
        current[name] ? null : (
          <Controller
            key={name}
            name={name}
            control={form.control}
            render={({ field, fieldState }) => (
              <DirectoryField
                required
                invalid={fieldState.invalid}
                api={api}
                source={name === "departmentId" ? "departments" : "accounts"}
                label={t(
                  name === "departmentId"
                    ? "roster.department"
                    : "fields.supervisorId",
                )}
                id={field.value}
                onChange={field.onChange}
              />
            )}
          />
        ),
      )}
      {!current.job && (
        <Controller
          name="job"
          control={form.control}
          render={({ field }) => (
            <div className="grid gap-1.5">
              <CatalogPicker
                api={api}
                kind="job"
                label={t("fields.job")}
                disabled={!!api.busy}
                value={field.value}
                onChange={field.onChange}
              />
              {errors.job?.name && (
                <p role="alert" className="text-sm text-destructive">
                  {t("admin:validation.required")}
                </p>
              )}
            </div>
          )}
        />
      )}
      {!current.employment && (
        <FormField
          label={t("fields.employment")}
          error={errors.employment?.message}
        >
          <Input required maxLength={255} {...form.register("employment")} />
        </FormField>
      )}
    </LifecycleDialog>
  );
}
