import { useTranslation } from "react-i18next";
import { Trash2 } from "lucide-react";
import { Controller, useWatch, type UseFormReturn } from "react-hook-form";
import { FormField } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { kinds, sources, units, type Draft } from "./payplan-schema";

export function PlanItemFields({
  form,
  index,
  remove,
}: {
  form: UseFormReturn<Draft>;
  index: number;
  remove: () => void;
}) {
  const { t } = useTranslation("hr");
  const { control, register } = form;
  const path = `items.${index}` as const;
  const { source, unit } = useWatch({ control, name: path });
  const errors = form.formState.errors.items?.[index];
  const allowed = {
    source: sources,
    kind: kinds.filter(
      (v) => source !== "tax" || v === "deduction" || v === "employer",
    ),
    unit: units.filter((v) =>
      source === "attendance"
        ? v !== "amount"
        : source === "profile" || source === "tax"
          ? v === "amount"
          : true,
    ),
  };
  return (
    <fieldset className="grid min-w-0 gap-3 rounded-lg border px-3 pb-3 sm:grid-cols-2">
      <legend className="px-1 text-sm font-medium">
        {t("payplan.line", { index: index + 1 })}
      </legend>
      {(["code", "name"] as const).map((key) => (
        <FormField
          key={key}
          label={t(key === "code" ? "payplan.itemCode" : "payplan.itemName")}
          error={errors?.[key]?.message}
        >
          <Input {...register(`${path}.${key}`)} required maxLength={255} />
        </FormField>
      ))}
      {(["source", "kind", "unit"] as const).map((key) => (
        <FormField
          key={key}
          label={t("payplan." + key)}
          error={errors?.[key]?.message}
        >
          <NativeSelect
            className="w-full"
            {...register(`${path}.${key}`, {
              onChange: () => {
                if (key === "source") {
                  form.setValue(`${path}.kind`, "");
                  form.setValue(`${path}.unit`, "");
                }
              },
            })}
            required
          >
            <NativeSelectOption value="">
              {t("payplan.choose")}
            </NativeSelectOption>
            {allowed[key].map((value) => (
              <NativeSelectOption key={value} value={value}>
                {t("payplan." + key + "s." + value)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </FormField>
      ))}
      <FormField
        label={t(unit === "amount" ? "payplan.fixed" : "payplan.rate")}
        error={errors?.rate?.message}
      >
        <Input inputMode="decimal" {...register(`${path}.rate`)} required />
      </FormField>
      {unit && unit !== "amount" && (
        <FormField
          label={t(
            unit === "hour"
              ? "payplan.minutes"
              : unit === "count"
                ? "payplan.count"
                : "payplan.days",
          )}
          error={errors?.quantity?.message}
        >
          <Input
            inputMode={unit === "day" ? "decimal" : "numeric"}
            {...register(`${path}.quantity`)}
            required
          />
        </FormField>
      )}
      <Controller
        name={`${path}.visible`}
        control={control}
        render={({ field }) => (
          <label className="flex items-center gap-2 self-end py-2 text-sm">
            <Checkbox checked={field.value} onCheckedChange={field.onChange} />
            {t("payplan.visible")}
          </label>
        )}
      />
      <Button
        type="button"
        variant="ghost"
        className="justify-self-end text-destructive"
        onClick={remove}
      >
        <Trash2 />
        {t("payplan.remove")}
      </Button>
    </fieldset>
  );
}
