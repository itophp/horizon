import { zodResolver } from "@hookform/resolvers/zod";
import { Plus, Trash2 } from "lucide-react";
import { Controller, useFieldArray, useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormChoiceSelect } from "@/components/shared/form-choice-select";
import { FormField } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import type { Indicator, Template } from "./performance";
import type { Actions } from "./runtime";

type Props = {
  api: Actions;
  title: string;
  stale: boolean;
  close: () => void;
  save: (definition: Record<string, unknown>) => void;
};

const text = z.string().trim().min(1, "required");
const weight = text.regex(
  /^(?:\d{1,2}(?:\.\d{1,2})?|100(?:\.0{1,2})?)$/,
  "performanceWeight",
);
const shared = { name: text.max(255), scope: text };
const indicatorFields = z.object({
  ...shared,
  ownerId: z.number().positive("required"),
  direction: text,
  source: text,
  window: text,
  unit: text,
  target: text,
  scoring: text,
  lowerLimit: z.string().trim(),
  upperLimit: z.string().trim(),
  evidence: text,
  weight,
});
const templateFields = z.object({
  ...shared,
  cycle: text,
  indicators: z.array(
    z.object({ versionId: z.number().positive("required"), weight }),
  ),
});

// Convert the two decimal places once. All totals and persisted values
// are integral hundredths of a percentage point.
function basisPoints(value: string) {
  const [whole, fraction = ""] = value.split(".");
  return Number(whole) * 100 + Number(fraction.padEnd(2, "0"));
}

export function IndicatorForm({
  api,
  title,
  close,
  stale,
  save,
  record,
}: Props & { record?: Indicator }) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(indicatorFields),
    defaultValues: {
      name: record?.name ?? "",
      scope: record?.scope ?? "",
      ownerId: record?.ownerId ?? 0,
      direction: record?.direction ?? "",
      source: record?.source ?? "",
      window: record?.window ?? "",
      unit: record?.unit ?? "",
      target: record?.target ?? "",
      scoring: record?.scoring ?? "",
      lowerLimit: record?.lowerLimit ?? "",
      upperLimit: record?.upperLimit ?? "",
      weight: record ? String(record.weightBps / 100) : "",
      evidence: record?.evidence ?? "",
    },
  });
  const { errors } = form.formState;
  return (
    <LifecycleDialog
      wide
      api={api}
      title={title}
      close={close}
      stale={stale}
      description={t("performance.indicatorHint")}
      action={t("performance.save")}
      dirty={form.formState.isDirty}
      submit={form.handleSubmit(({ weight, ...fields }) =>
        save({ ...fields, weightBps: basisPoints(weight) }),
      )}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {(["name", "scope"] as const).map((key) => (
          <FormField
            key={key}
            label={t("performance." + key)}
            error={errors[key]?.message}
          >
            <Input
              {...form.register(key)}
              maxLength={key === "name" ? 255 : undefined}
              required
            />
          </FormField>
        ))}
        <Controller
          control={form.control}
          name="ownerId"
          render={({ field, fieldState }) => (
            <DirectoryField
              label={t("performance.owner")}
              api={api}
              id={field.value}
              onChange={field.onChange}
              invalid={!!fieldState.error}
              source="accounts"
              required
            />
          )}
        />
        <FormField
          label={t("performance.direction")}
          error={errors.direction?.message}
        >
          <FormChoiceSelect
            control={form.control}
            name="direction"
            className="w-full"
            required
            options={["higher", "lower", "milestone"].map((value) => ({
              value,
              label: t("performance.directions." + value),
            }))}
          />
        </FormField>
        {(
          [
            "source",
            "window",
            "unit",
            "target",
            "lowerLimit",
            "upperLimit",
          ] as const
        ).map((key) => (
          <FormField
            key={key}
            label={t("performance." + key)}
            error={errors[key]?.message}
          >
            <Input
              {...form.register(key)}
              required={key !== "lowerLimit" && key !== "upperLimit"}
            />
          </FormField>
        ))}
      </div>
      <FormField
        label={t("performance.suggested")}
        error={errors.weight?.message}
      >
        <Input {...form.register("weight")} inputMode="decimal" required />
      </FormField>
      {(["scoring", "evidence"] as const).map((key) => (
        <FormField
          key={key}
          label={t("performance." + key)}
          error={errors[key]?.message}
        >
          <Textarea rows={3} required {...form.register(key)} />
        </FormField>
      ))}
    </LifecycleDialog>
  );
}

export function TemplateForm({
  api,
  title,
  close,
  stale,
  save,
  record,
}: Props & { record?: Template }) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(templateFields),
    defaultValues: {
      name: record?.name ?? "",
      scope: record?.scope ?? "",
      cycle: record?.cycle ?? "",
      indicators:
        record?.indicators.map(({ versionId, weightBps }) => ({
          versionId,
          weight: String(weightBps / 100),
        })) ?? [],
    },
  });
  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: "indicators",
  });
  const { errors } = form.formState;
  const indicators = useWatch({ control: form.control, name: "indicators" });
  const total = indicators.reduce((sum, row) => {
    const parsed = weight.safeParse(row.weight);
    return parsed.success ? sum + basisPoints(parsed.data) : sum;
  }, 0);
  return (
    <LifecycleDialog
      wide
      title={title}
      close={close}
      stale={stale}
      api={api}
      description={t("performance.templateHint")}
      action={t("performance.saveDraft")}
      dirty={form.formState.isDirty}
      submit={form.handleSubmit(({ indicators, ...fields }) =>
        save({
          ...fields,
          indicators: indicators.map(({ versionId, weight }) => ({
            versionId,
            weightBps: basisPoints(weight),
          })),
        }),
      )}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField label={t("performance.name")} error={errors.name?.message}>
          <Input {...form.register("name")} maxLength={255} required />
        </FormField>
        <FormField label={t("performance.cycle")} error={errors.cycle?.message}>
          <FormChoiceSelect
            control={form.control}
            name="cycle"
            className="w-full"
            required
            options={["monthly", "quarterly", "annual"].map((value) => ({
              value,
              label: t("performance.cycles." + value),
            }))}
          />
        </FormField>
      </div>
      <FormField label={t("performance.scope")} error={errors.scope?.message}>
        <Input {...form.register("scope")} required />
      </FormField>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{t("performance.weights")}</h3>
        <Button
          type="button"
          variant="outline"
          onClick={() => append({ versionId: 0, weight: "" })}
        >
          <Plus />
          {t("performance.add")}
        </Button>
      </div>
      {fields.map((row, index) => (
        <div
          key={row.id}
          className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-3 sm:grid-cols-[minmax(0,1fr)_8rem_auto]"
        >
          <Controller
            control={form.control}
            name={`indicators.${index}.versionId`}
            render={({ field, fieldState }) => (
              <div className="col-span-2 grid min-w-0 gap-1.5 sm:col-span-1">
                <span className="text-sm font-medium">
                  {t("performance.indicator")}
                </span>
                <DirectoryReference
                  label={t("performance.indicator")}
                  source={api.directory("indicator")}
                  disabled={!!api.busy}
                  id={field.value}
                  showClear={false}
                  onChange={(id, item) => {
                    field.onChange(id);
                    if (
                      item &&
                      "weightBps" in item &&
                      typeof item.weightBps === "number"
                    ) {
                      form.setValue(
                        `indicators.${index}.weight`,
                        String(item.weightBps / 100),
                        { shouldDirty: true, shouldValidate: true },
                      );
                    }
                  }}
                />
                {fieldState.error && (
                  <span role="alert" className="text-sm text-destructive">
                    {t("admin:validation.required")}
                  </span>
                )}
              </div>
            )}
          />
          <FormField
            label={t("performance.percent")}
            error={errors.indicators?.[index]?.weight?.message}
          >
            <Input
              inputMode="decimal"
              {...form.register(`indicators.${index}.weight`)}
              required
            />
          </FormField>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="mt-6"
            aria-label={t("performance.remove", { index: index + 1 })}
            onClick={() => remove(index)}
          >
            <Trash2 />
          </Button>
        </div>
      ))}
      <p
        role="status"
        className="flex flex-wrap justify-between gap-2 text-sm font-medium tabular-nums"
      >
        {t("performance.currentTotal", { value: total / 100 })}
        {total !== 10000 && (
          <span className="text-muted-foreground">
            {t(total < 10000 ? "performance.remaining" : "performance.excess", {
              value: Math.abs(total - 10000) / 100,
            })}
          </span>
        )}
      </p>
    </LifecycleDialog>
  );
}
