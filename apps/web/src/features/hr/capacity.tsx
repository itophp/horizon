import { useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { PencilLine } from "lucide-react";
import { Controller, useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import { type Actions, type RuntimeProps, useHR, useScopeKey } from "./runtime";

const summary = z.object({
  month: z.string(),
  cutoff: z.string(),
  items: z.array(
    z.object({
      departmentId: z.number().optional(),
      jobId: z.number().optional(),
      baseId: z.number().optional(),
      headcount: z.number().optional(),
      since: z.string().optional(),
    }),
  ),
});
type Summary = z.infer<typeof summary>;

const adjustment = z.object({
  departmentId: z.number().positive(),
  jobId: z.number().positive(),
  headcount: z.number().int().nonnegative(),
});

export function CapacityAdjustment(runtime: RuntimeProps) {
  const identity = useScopeKey();
  const { t } = useTranslation("hr");
  if (!runtime.data) return <Loading />;
  const result = summary.safeParse(runtime.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return (
    <Allocation
      key={identity + result.data.month}
      runtime={runtime}
      data={result.data}
    />
  );
}

function Allocation({
  runtime,
  data,
}: {
  runtime: RuntimeProps;
  data: Summary;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [snapshot, setSnapshot] = useState<Summary>();
  const allowed =
    api.can("adjust", "hr.capacity.adjust") &&
    api.directory("departments").allowed &&
    api.directory("job").allowed &&
    api.permissions.includes("identity.departments.read");
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p className="min-w-0 flex-1 basis-80 text-sm text-muted-foreground">
        {t("capacity.basis", { cutoff: data.cutoff })}
      </p>
      {allowed && (
        <Button
          disabled={!!api.busy}
          type="button"
          onClick={() => {
            api.clear();
            setSnapshot(data);
          }}
        >
          <PencilLine aria-hidden />
          {t("capacity.adjust")}
        </Button>
      )}
      {allowed && snapshot ? (
        <Editor
          api={api}
          data={data}
          snapshot={snapshot}
          close={() => {
            api.clear();
            setSnapshot(undefined);
          }}
        />
      ) : api.error ? (
        <ErrorBanner error={api.error} />
      ) : null}
    </div>
  );
}

function Editor({
  api,
  data,
  snapshot,
  close,
}: {
  api: Actions;
  data: Summary;
  snapshot: Summary;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(adjustment),
    defaultValues: { departmentId: 0, jobId: 0 },
  });
  const [department, job] = useWatch({
    control: form.control,
    name: ["departmentId", "jobId"],
  });
  const selected = (row: Summary["items"][number]) =>
    row.departmentId === department && row.jobId === job;
  const current = snapshot.items.find(selected);
  const stale = current?.baseId !== data.items.find(selected)?.baseId;
  const submit = form.handleSubmit((input) =>
    api.run("adjust", async (signal) => {
      await api.request(
        "adjust",
        {
          ...input,
          month: snapshot.month,
          baseId: current?.baseId ?? 0,
        },
        z.object({ id: z.number() }),
        signal,
        true,
      );
      close();
      await api.emit("reload");
    }),
  );
  return (
    <LifecycleDialog
      title={t("capacity.adjust")}
      description={t("capacity.help", { month: snapshot.month })}
      action={t("capacity.save")}
      api={api}
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={stale}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {(["departmentId", "jobId"] as const).map((name) => (
          <Controller
            key={name}
            control={form.control}
            name={name}
            render={({ field, fieldState }) => (
              <DirectoryField
                label={t(
                  name === "departmentId" ? "roster.department" : "fields.job",
                )}
                source={name === "departmentId" ? "departments" : "job"}
                api={api}
                required
                invalid={fieldState.invalid}
                id={field.value}
                onChange={field.onChange}
              />
            )}
          />
        ))}
      </div>
      {department > 0 && job > 0 && (
        <p role="status" className="text-sm text-muted-foreground">
          {current?.baseId
            ? t("capacity.current", {
                since: current.since,
                headcount: current.headcount,
              })
            : t("capacity.newPlan")}
        </p>
      )}
      <FormField
        label={t("capacity.newHeadcount")}
        error={form.formState.errors.headcount && t("capacity.invalidCount")}
      >
        <Input
          type="number"
          min={0}
          step={1}
          {...form.register("headcount", { valueAsNumber: true })}
        />
      </FormField>
    </LifecycleDialog>
  );
}
