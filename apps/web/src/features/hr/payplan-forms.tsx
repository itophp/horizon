import { useState } from "react";
import { useTranslation } from "react-i18next";
import { zodResolver } from "@hookform/resolvers/zod";
import { PencilLine, Plus } from "lucide-react";
import { Controller, useFieldArray, useForm, useWatch } from "react-hook-form";
import { FormField } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { ack } from "./contract";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import { PlanItemFields } from "./payplan-items";
import {
  bases,
  defaults,
  draftSchema,
  incentives,
  makeDefinition,
  roundings,
  trialSchema,
  type Plan,
  type Trial,
} from "./payplan-schema";
import { PayPlanTrial } from "./payplan-trial";
import type { Actions } from "./runtime";

type Preview = { definition: ReturnType<typeof makeDefinition>; trial: Trial };

export function PlanForm({
  api,
  plan,
  stale,
  close,
}: {
  api: Actions;
  plan?: Plan;
  stale: boolean;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(draftSchema),
    defaultValues: defaults(plan),
  });
  const {
    control,
    register,
    formState: { errors },
  } = form;
  const lines = useFieldArray({ control, name: "items" });
  const basis = useWatch({ control, name: "basis" });
  const [preview, setPreview] = useState<Preview>();
  const previewPlan = form.handleSubmit((values) =>
    api.run("preview", async (signal) => {
      const definition = makeDefinition(values, plan?.version ?? 0);
      const trial = await api.request(
        "preview",
        { definition },
        trialSchema,
        signal,
      );
      setPreview({ definition, trial });
    }),
  );
  function send(result: Preview) {
    return api.run("request", async (signal) => {
      const record = await api.request(
        "request",
        { definition: result.definition, token: result.trial.token },
        ack,
        signal,
        true,
      );
      close();
      if (api.permissions.includes("hr.payPlan.get"))
        await api.emit("open", { id: record.id });
      else await api.emit("reload");
    });
  }
  const salaryOptions = {
    basis: { group: "bases", options: bases },
    incentive: {
      group: "incentives",
      options: incentives.filter(
        (v) => v !== "included" || basis === "monthly",
      ),
    },
    rounding: { group: "roundings", options: roundings },
  };
  const references = [
    { name: "payerId", source: "payer", label: "payer", allowed: !plan },
    {
      name: "departmentId",
      source: "departments",
      label: "department",
      allowed:
        api.directory("departments").allowed &&
        api.permissions.includes("identity.departments.read"),
    },
    {
      name: "jobId",
      source: "job",
      label: "job",
      allowed: api.directory("job").allowed,
    },
  ] as const;
  return (
    <LifecycleDialog
      api={api}
      title={t(plan ? "payplan.revise" : "payplan.create")}
      wide
      description={t("payplan.hint")}
      action={t(preview ? "payplan.request" : "payplan.preview")}
      dirty={form.formState.isDirty}
      stale={stale}
      close={close}
      submit={
        preview
          ? (e) => {
              e.preventDefault();
              void send(preview);
            }
          : previewPlan
      }
    >
      {preview ? (
        <>
          <h3 className="break-all text-sm font-semibold">
            {t("payplan.versionLabel", {
              name: preview.definition.name,
              version: preview.definition.baseVersion + 1,
            })}
          </h3>
          <PayPlanTrial
            trial={preview.trial}
            basis={preview.definition.basis}
            items={preview.definition.items}
          />
          <Button
            variant="outline"
            type="button"
            className="justify-self-start"
            onClick={() => {
              api.clear();
              setPreview(undefined);
            }}
          >
            <PencilLine />
            {t("payplan.edit")}
          </Button>
        </>
      ) : (
        <>
          <div className="grid min-w-0 gap-3 sm:grid-cols-2">
            {plan && (
              <FormField label={t("payplan.payer")}>
                <Input value={plan.payer} readOnly />
              </FormField>
            )}
            {references.map(
              (ref) =>
                ref.allowed && (
                  <Controller
                    key={ref.name}
                    control={control}
                    name={ref.name}
                    render={({ field }) => (
                      <DirectoryField
                        source={ref.source}
                        label={t("payplan." + ref.label)}
                        api={api}
                        id={field.value}
                        onChange={field.onChange}
                        required={ref.name === "payerId"}
                        invalid={!!errors[ref.name]}
                      />
                    )}
                  />
                ),
            )}
            {(["code", "name", "cost", "effectiveDate"] as const).map((key) => (
              <FormField
                key={key}
                label={t("payplan." + key)}
                error={errors[key]?.message}
              >
                <Input
                  {...register(key)}
                  required
                  readOnly={!!plan && key === "code"}
                  type={key === "effectiveDate" ? "date" : "text"}
                  maxLength={255}
                />
              </FormField>
            ))}
            {(["basis", "incentive", "rounding"] as const).map((key) => (
              <FormField
                key={key}
                label={t("payplan." + key)}
                error={errors[key]?.message}
              >
                <NativeSelect
                  className="w-full"
                  {...register(key, {
                    onChange: (e) => {
                      if (
                        key === "basis" &&
                        e.target.value !== "monthly" &&
                        form.getValues("incentive") === "included"
                      )
                        form.setValue("incentive", "");
                    },
                  })}
                  required
                >
                  <NativeSelectOption value="">
                    {t("payplan.choose")}
                  </NativeSelectOption>
                  {salaryOptions[key].options.map((option) => (
                    <NativeSelectOption key={option} value={option}>
                      {t("payplan." + salaryOptions[key].group + "." + option)}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </FormField>
            ))}
          </div>
          <section className="grid gap-3 border-t pt-3">
            <h3 className="text-sm font-medium">{t("payplan.sample")}</h3>
            <p className="text-sm text-muted-foreground">
              {t("payplan.sampleHint")} {t("payplan.amountHint")}
            </p>
            <div className="grid min-w-0 gap-3 sm:grid-cols-3">
              <FormField
                label={t(basis ? "payplan.rates." + basis : "payplan.rate")}
                error={errors.rate?.message}
              >
                <Input inputMode="decimal" {...register("rate")} required />
              </FormField>
              <FormField
                label={t(
                  basis === "hourly" ? "payplan.minutes" : "payplan.days",
                )}
                error={errors.quantity?.message}
              >
                <Input
                  inputMode={basis === "hourly" ? "numeric" : "decimal"}
                  {...register("quantity")}
                  required
                />
              </FormField>
              {basis === "monthly" && (
                <FormField
                  label={t("payplan.fullDays")}
                  error={errors.fullDays?.message}
                >
                  <Input
                    inputMode="decimal"
                    {...register("fullDays")}
                    required
                  />
                </FormField>
              )}
            </div>
          </section>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
            <h3 className="text-sm font-medium">{t("payplan.items")}</h3>
            <Button
              type="button"
              variant="outline"
              onClick={() =>
                lines.append({
                  code: "",
                  name: "",
                  kind: "",
                  source: "",
                  unit: "",
                  rate: "",
                  quantity: "",
                  visible: false,
                })
              }
            >
              <Plus />
              {t("payplan.add")}
            </Button>
          </div>
          {lines.fields.map((item, index) => (
            <PlanItemFields
              key={item.id}
              form={form}
              index={index}
              remove={() => lines.remove(index)}
            />
          ))}
        </>
      )}
    </LifecycleDialog>
  );
}
