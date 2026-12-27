import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import type { Actions } from "./runtime";

const kind = z.enum(["monthly", "hourly"]);
const current = z.enum(["monthly", "hourly", ""]);
export const defaults = z.object({
  day: z.string(),
  items: z.array(
    z.object({
      id: z.number(),
      jobId: z.number(),
      payType: kind,
      effectiveDate: z.string(),
    }),
  ),
});
type Defaults = z.infer<typeof defaults>;
const saved = z.object({ id: z.number() });
const newDefault = z.object({
  jobId: z.number().positive(),
  payType: kind,
  effectiveDate: z.iso.date(),
});
const basis = z.object({
  job: z.string(),
  effectiveDate: z.string(),
  baseId: z.number(),
  defaultId: z.number(),
  jobDefault: current,
  previousType: current,
});
const person = basis.extend({
  id: z.string(),
  name: z.string(),
  employeeNo: z.string(),
  department: z.string(),
  day: z.string(),
  postingDate: z.string(),
  postingRevision: z.number(),
  payType: z.enum(["monthly", "hourly", "pending"]),
  source: z.enum(["personal", "retained", "default", "decision", "unknown"]),
});
const move = basis.extend({
  changeId: z.string(),
  priorId: z.number(),
  choice: z.enum(["default", "retain", ""]),
});
export const payDetail = z.object({ person, moves: z.array(move) });
export type PayDetail = z.infer<typeof payDetail>;
export type Target = PayDetail["person"] | PayDetail["moves"][number];

function Options({
  value,
  onChange,
  invalid,
  disabled,
  items,
}: {
  value?: string;
  onChange: (v: unknown) => void;
  invalid: boolean;
  disabled: boolean;
  items: [string, string][];
}) {
  const { t } = useTranslation("hr");
  return (
    <fieldset className="grid gap-2">
      <legend className="mb-2 text-sm font-medium">
        {t("paytype.payType")}
      </legend>
      <RadioGroup
        aria-label={t("paytype.payType")}
        aria-invalid={invalid}
        value={value ?? ""}
        onValueChange={onChange}
        disabled={disabled}
      >
        {items.map(([key, label]) => (
          <label
            key={key}
            className="flex min-w-0 cursor-pointer items-center gap-3 rounded-md border p-3 text-sm"
          >
            <RadioGroupItem value={key} />
            {label}
          </label>
        ))}
      </RadioGroup>
      {invalid && (
        <p role="alert" className="text-sm text-destructive">
          {t("admin:validation.required")}
        </p>
      )}
    </fieldset>
  );
}

export function DefaultForm({
  api,
  snapshot,
  data,
  close,
}: {
  api: Actions;
  snapshot: Defaults;
  data: Defaults;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(newDefault),
    defaultValues: { jobId: 0, effectiveDate: snapshot.day },
  });
  const [job, date] = useWatch({
    control: form.control,
    name: ["jobId", "effectiveDate"],
  });
  // Server orders by effective date, then by version, newest first.
  const match = (entry: Defaults["items"][number]) =>
    entry.jobId === job && entry.effectiveDate <= date;
  const prior = snapshot.items.find(match);
  const submit = form.handleSubmit((input) =>
    api.run("setDefault", async (signal) => {
      await api.request(
        "setDefault",
        { ...input, baseId: prior?.id ?? 0 },
        saved,
        signal,
        true,
      );
      close();
      await api.emit("reload");
    }),
  );
  return (
    <LifecycleDialog
      title={t("paytype.setDefault")}
      description={t("paytype.defaultHelp")}
      action={t("paytype.save")}
      api={api}
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={prior?.id !== data.items.find(match)?.id}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Controller
          control={form.control}
          name="jobId"
          render={({ field, fieldState }) => (
            <DirectoryField
              label={t("fields.job")}
              source="job"
              required
              api={api}
              id={field.value}
              invalid={fieldState.invalid}
              onChange={field.onChange}
            />
          )}
        />
        <FormField
          label={t("paytype.effectiveDate")}
          error={form.formState.errors.effectiveDate ? "required" : undefined}
        >
          <Input
            type="date"
            {...form.register("effectiveDate")}
            disabled={!!api.busy}
          />
        </FormField>
      </div>
      {job > 0 && date && (
        <p role="status" className="text-sm text-muted-foreground">
          {prior
            ? t("paytype.prior", {
                since: prior.effectiveDate,
                value: t("paytype.types." + prior.payType),
              })
            : t("paytype.unset")}
        </p>
      )}
      <Controller
        control={form.control}
        name="payType"
        render={({ field, fieldState }) => (
          <Options
            value={field.value}
            onChange={field.onChange}
            invalid={fieldState.invalid}
            disabled={!!api.busy}
            items={[
              ["monthly", t("paytype.types.monthly")],
              ["hourly", t("paytype.types.hourly")],
            ]}
          />
        )}
      />
    </LifecycleDialog>
  );
}

const choiceSchema = z.object({
  choice: z.enum(["monthly", "hourly", "default", "retain"]),
});

export function ChoiceForm({
  api,
  target,
  data,
  close,
}: {
  api: Actions;
  target: Target;
  data: PayDetail;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({ resolver: zodResolver(choiceSchema) });
  const proposed = "changeId" in target;
  const transfer = proposed || target.source === "decision";
  const event = proposed ? "decide" : "assign";
  const active = proposed
    ? data.moves.find((m) => m.changeId === target.changeId)
    : data.person;
  const stale =
    active?.baseId !== target.baseId ||
    active.defaultId !== target.defaultId ||
    (proposed
      ? !("priorId" in active) || active.priorId !== target.priorId
      : data.person.postingRevision !== target.postingRevision);
  const when = transfer ? target.effectiveDate : target.day;
  const items: [string, string][] = [];
  if (transfer)
    items.push([
      "retain",
      t("paytype.retain", { value: t("paytype.types." + target.previousType) }),
    ]);
  if (target.jobDefault)
    items.push([
      "default",
      t("paytype.useDefault", {
        value: t("paytype.types." + target.jobDefault),
      }),
    ]);
  if (!transfer)
    for (const name of kind.options)
      items.push([
        name,
        t("paytype.personal", { value: t("paytype.types." + name) }),
      ]);
  const submit = form.handleSubmit(({ choice }) =>
    api.run(event, async (signal) => {
      const basis = proposed
        ? { changeId: target.changeId, priorId: target.priorId }
        : { day: target.day, postingRevision: target.postingRevision };
      await api.request(
        event,
        {
          ...basis,
          id: data.person.id,
          baseId: target.baseId,
          defaultId: target.defaultId,
          choice,
        },
        saved,
        signal,
        true,
      );
      close();
      await api.emit("reload");
    }),
  );
  return (
    <LifecycleDialog
      title={t(transfer ? "paytype.decide" : "paytype.assign")}
      description={t(proposed ? "paytype.proposedHelp" : "paytype.assignHelp", {
        name: data.person.name,
        job: target.job,
        day: when,
      })}
      action={t("paytype.save")}
      api={api}
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={stale}
    >
      {!target.jobDefault && (
        <p className="text-sm text-muted-foreground">{t("paytype.unset")}</p>
      )}
      <Controller
        control={form.control}
        name="choice"
        render={({ field, fieldState }) => (
          <Options
            value={field.value}
            onChange={field.onChange}
            invalid={fieldState.invalid}
            disabled={!!api.busy}
            items={items}
          />
        )}
      />
    </LifecycleDialog>
  );
}
