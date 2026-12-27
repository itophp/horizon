import { useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { Alert } from "@/components/ui/alert";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Textarea } from "@/components/ui/textarea";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import type { Actions } from "./runtime";
import {
  option,
  position,
  type Position,
  type Profile,
  type Check,
  type SalaryPlan,
} from "./salary-contract";

const plans = z.object({ items: z.array(option) });
const amount = z.string().regex(/^\d{1,13}(\.\d{1,2})?$/, "hrSalaryAmount");
const schema = z.object({
  day: z.iso.date("required"),
  reason: z.string().trim().max(1000),
  standard: amount.optional(),
  target: amount.optional(),
  fixed: z.array(amount),
});
type Props = {
  api: Actions;
  person: Profile;
  task?: Check;
  stale: boolean;
  close: () => void;
};

function PlanSelector({
  api,
  person,
  day,
  posting,
  plan,
  onChange,
}: {
  api: Actions;
  person: Profile;
  day: string;
  posting: Position;
  plan?: SalaryPlan;
  onChange: (value?: SalaryPlan) => void;
}) {
  const { t } = useTranslation("hr");
  const label = t("salary.plan");
  const scope = {
    payerId: person.payerId,
    day,
    payType: posting.payType,
    departmentId: posting.departmentId,
    jobId: posting.jobId,
  };
  if (!api.can("planOptions", "hr.payPlan.options"))
    return <Alert>{t("salary.noPlan")}</Alert>;
  return (
    <div className="grid gap-1.5 text-sm font-medium">
      <span>{label}</span>
      <DirectoryReference
        label={label}
        disabled={!!api.busy}
        id={plan?.id ?? 0}
        source={{
          source: "pay-plan-" + JSON.stringify(scope),
          permission: "hr.payPlan.options",
          load: async (input, signal) => ({
            data: await api.request(
              "planOptions",
              { ...scope, ...input },
              plans,
              signal,
            ),
          }),
        }}
        onChange={(_, selected) =>
          onChange(selected ? option.parse(selected) : undefined)
        }
      />
    </div>
  );
}

export function SalaryForm({ api, person, task, stale, close }: Props) {
  const { t } = useTranslation("hr");
  const [checked, setChecked] = useState<{ day: string; posting: Position }>();
  const [plan, setPlan] = useState<SalaryPlan>();
  const [keep, setKeep] = useState(false);
  const posting = checked?.posting;
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { day: task?.day ?? person.today, reason: "", fixed: [] },
  });
  const {
    register,
    formState: { errors },
  } = form;
  function selectPlan(next?: SalaryPlan) {
    setPlan(next);
    form.unregister(["standard", "target", "fixed"]);
    form.setValue("fixed", []);
    form.clearErrors();
  }
  const ready = posting && posting.payType !== "pending";
  const submit = form.handleSubmit((v) => {
    if (!ready) {
      return api.run("context", async (signal) => {
        const result = await api.request(
          "context",
          { id: person.id, day: v.day },
          position,
          signal,
        );
        setChecked({ day: v.day, posting: result });
      });
    }
    if (!keep && !plan) {
      form.setError("root", { message: "required" });
      return;
    }
    return api.run("request", async (signal) => {
      const request = {
        id: person.id,
        day: v.day,
        previousId: posting.previousId,
        payTypeId: posting.payTypeId,
        source: task?.source ?? "",
        reason: v.reason,
        keep,
        ...(!keep && plan
          ? {
              planId: plan.id,
              standard: v.standard,
              target: v.target,
              fixed: plan.items
                .filter((i) => i.source === "profile")
                .map((item, i) => ({ code: item.code, amount: v.fixed[i] })),
            }
          : {}),
      };
      await api.request("request", { request }, ack, signal, true);
      close();
      await api.emit("reload");
    });
  });
  return (
    <LifecycleDialog
      wide
      api={api}
      title={task ? t("salary.sources." + task.kind) : t("salary.manual")}
      description={t("salary.case", {
        name: person.name,
        number: person.employeeNo,
        payer: person.payer,
      })}
      action={t(ready ? "salary.send" : "salary.load")}
      dirty={form.formState.isDirty || !!plan || keep}
      stale={stale}
      close={close}
      submit={submit}
    >
      <FormField label={t("payplan.effectiveDate")} error={errors.day?.message}>
        <Input
          type="date"
          min={task?.day ?? person.since}
          {...register("day", {
            onChange: () => {
              setChecked(undefined);
              setKeep(false);
              selectPlan();
              api.clear();
            },
          })}
        />
      </FormField>
      {posting?.payType === "pending" && (
        <Alert>{t("salary.pendingType")}</Alert>
      )}
      {ready && (
        <>
          <div className="grid gap-2 rounded-lg border p-3 text-sm">
            <p>
              {posting.job}
              {t("salary.separator")}
              {t("paytype.types." + posting.payType)}
            </p>
            {posting.previous && (
              <>
                <p>
                  {t("salary.previous")}
                  {t("salary.separator")}
                  {t("payplan.bases." + posting.basis)} {t("salary.separator")}
                  {t("salary.money", { value: posting.previous.standard })}
                </p>
                {posting.previous.target && (
                  <p>
                    {t("salary.target")}
                    {t("salary.separator")}
                    {posting.previous.target}
                  </p>
                )}
                {posting.previous.fixed.map((i) => (
                  <p key={i.code}>
                    {i.name}
                    {t("salary.separator")}
                    {t("salary.money", { value: i.amount })}
                  </p>
                ))}
              </>
            )}
          </div>
          {posting.previous && (
            <FormField label={t("salary.check")}>
              <NativeSelect
                value={keep ? "keep" : "adjust"}
                onChange={(e) => {
                  setKeep(e.target.value === "keep");
                  selectPlan();
                }}
              >
                <NativeSelectOption value="adjust">
                  {t("salary.kinds.adjust")}
                </NativeSelectOption>
                <NativeSelectOption value="keep">
                  {t("salary.kinds.keep")}
                </NativeSelectOption>
              </NativeSelect>
            </FormField>
          )}
          {!keep && (
            <>
              <PlanSelector
                api={api}
                person={person}
                day={checked.day}
                posting={posting}
                plan={plan}
                onChange={selectPlan}
              />
              {errors.root && (
                <p role="alert" className="text-sm text-destructive">
                  {t("admin:validation.required")}
                </p>
              )}
              {plan && (
                <div key={plan.id} className="grid gap-3 sm:grid-cols-2">
                  <p className="text-sm text-muted-foreground sm:col-span-2">
                    {t("salary.planVersion", {
                      name: plan.label,
                      version: plan.version,
                    })}{" "}
                    {t("salary.separator")}
                    {t("payplan.incentives." + plan.incentive)}
                  </p>
                  <FormField
                    label={t("salary.rates." + plan.basis)}
                    error={errors.standard?.message}
                  >
                    <Input inputMode="decimal" {...register("standard")} />
                  </FormField>
                  {plan.incentive !== "none" && (
                    <FormField
                      label={t("salary.target")}
                      error={errors.target?.message}
                    >
                      <Input inputMode="decimal" {...register("target")} />
                    </FormField>
                  )}
                  {plan.items
                    .filter((i) => i.source === "profile")
                    .map((item, i) => (
                      <FormField
                        key={item.code}
                        label={t("salary.itemAmount", { name: item.name })}
                        error={errors.fixed?.[i]?.message}
                      >
                        <Input
                          inputMode="decimal"
                          {...register(`fixed.${i}`)}
                        />
                      </FormField>
                    ))}
                </div>
              )}
            </>
          )}
          <FormField label={t("salary.reason")} error={errors.reason?.message}>
            <Textarea maxLength={1000} {...register("reason")} />
          </FormField>
        </>
      )}
    </LifecycleDialog>
  );
}
