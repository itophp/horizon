import { type ReactNode } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useFieldArray, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { Plus, Save, Trash2 } from "lucide-react";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { ack } from "./contract";
import {
  adjustmentKinds,
  lineKinds,
  settlementDraft,
  type Settlement,
} from "./departure-contract";
import type { SettlementMode, SettlementProps } from "./departure-settlement";
import { LifecycleDialog } from "./lifecycle-dialog";
import { versionOf } from "./lifecycle-contract";

type Props = SettlementProps & { data: Settlement };

export function SettlementEditor({
  data,
  api,
  record,
  change,
  stale,
  close,
  children,
}: Props & { children: ReactNode }) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(settlementDraft),
    defaultValues: settlementDraft.parse(data),
  });
  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: "lines",
  });
  const save = (submit: boolean) =>
    form.handleSubmit((draft) =>
      api.run("settlementSave", async (signal) => {
        await api.request(
          "settlementSave",
          { ...versionOf(data), ...draft, submit, basis: data.basis },
          ack,
          signal,
          true,
        );
        close();
        await api.emit("reload");
      }),
    );
  return (
    <LifecycleDialog
      api={api}
      title={t("departure.edit")}
      wide
      description={t("departure.summary", {
        name: record.name,
        department: record.department,
        date: change.effectiveDate,
      })}
      action={t("departure.submit")}
      dirty={form.formState.isDirty}
      stale={stale}
      close={close}
      submit={save(true)}
      secondary={
        <Button
          type="button"
          variant="outline"
          disabled={!!api.busy || stale}
          onClick={() => void save(false)()}
        >
          <Save />
          {t("departure.save")}
        </Button>
      }
    >
      {children}
      <p className="text-sm text-muted-foreground">
        {t("departure.draftHint")}
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        {(["start", "cutoff"] as const).map((key) => (
          <FormField key={key} label={t("departure.fields." + key)}>
            <Input type="date" {...form.register(key)} />
          </FormField>
        ))}
      </div>
      <FormField label={t("departure.fields.differenceReason")}>
        <Input {...form.register("differenceReason")} />
      </FormField>
      <div className="grid gap-3 sm:grid-cols-3">
        {(["days", "minutes", "fullDays"] as const).map((key) => (
          <FormField key={key} label={t("departure.fields." + key)}>
            <Input
              inputMode={key === "minutes" ? "numeric" : "decimal"}
              {...form.register(key)}
            />
          </FormField>
        ))}
      </div>
      <FormField label={t("departure.fields.attendance")}>
        <Textarea
          rows={2}
          placeholder={t("departure.attendanceHint")}
          {...form.register("attendance")}
        />
      </FormField>
      <div className="grid gap-3">
        <h3 className="font-medium">{t("departure.details")}</h3>
        <p className="text-sm text-muted-foreground">
          {t("departure.detailsHint")}
        </p>
        {fields.map((item, index) => (
          <fieldset
            key={item.id}
            className="grid min-w-0 gap-3 rounded-md border p-3 sm:grid-cols-3"
          >
            <legend className="px-1 text-sm font-medium">
              {t("departure.line", { index: index + 1 })}
            </legend>
            <FormField label={t("departure.fields.kind")}>
              <NativeSelect {...form.register(`lines.${index}.kind`)}>
                {lineKinds.map((k) => (
                  <NativeSelectOption key={k} value={k}>
                    {t("departure.kinds." + k)}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </FormField>
            {(
              [
                "name",
                "period",
                "quantity",
                "unitPrice",
                "amount",
                "source",
              ] as const
            ).map((field) => (
              <div
                key={field}
                className={field === "source" ? "sm:col-span-2" : ""}
              >
                <FormField label={t("departure.fields." + field)}>
                  <Input
                    inputMode={
                      ["amount", "quantity", "unitPrice"].includes(field)
                        ? "decimal"
                        : "text"
                    }
                    {...form.register(`lines.${index}.${field}`)}
                  />
                </FormField>
              </div>
            ))}
            <Button
              className="self-end"
              type="button"
              variant="ghost"
              onClick={() => remove(index)}
            >
              <Trash2 />
              {t("departure.deleteLine", { index: index + 1 })}
            </Button>
          </fieldset>
        ))}
        <Button
          type="button"
          className="justify-self-start"
          variant="outline"
          onClick={() =>
            append({
              kind: "earning",
              name: "",
              period: "",
              quantity: "",
              unitPrice: "",
              amount: "",
              source: "",
            })
          }
        >
          <Plus />
          {t("departure.addLine")}
        </Button>
      </div>
      <FormField label={t("departure.fields.note")}>
        <Textarea
          rows={3}
          placeholder={t("departure.noteHint")}
          {...form.register("note")}
        />
      </FormField>
    </LifecycleDialog>
  );
}

export function SettlementDecision({
  api,
  mode,
  data,
  record,
  change,
  stale,
  close,
}: Props & { mode: Exclude<SettlementMode, "edit"> }) {
  const { t } = useTranslation("hr");
  const pay = mode === "pay";
  const adjust = mode === "adjust";
  const voucher = pay || adjust;
  const required = z.string().trim().min(1, "required");
  const field = voucher ? required : z.string();
  const form = useForm({
    resolver: zodResolver(
      z.object({
        note: mode === "return" || adjust ? required : z.string().trim(),
        kind: adjust ? required : z.string(),
        day: field,
        amount: field,
        reference: field,
      }),
    ),
    defaultValues: { note: "", kind: "", day: "", amount: "", reference: "" },
  });
  const submit = form.handleSubmit(({ note, kind, day, amount, reference }) => {
    const event = adjust
      ? "settlementAdjust"
      : pay
        ? "settlementPay"
        : "settlementReview";
    return api.run(event, async (signal) => {
      const input = voucher
        ? { day, amount, reference, ...(adjust ? { kind, note } : {}) }
        : { approve: mode === "approve", note };
      await api.request(
        event,
        { ...versionOf(data), ...input },
        ack,
        signal,
        true,
      );
      close();
      await api.emit("reload");
    });
  });
  return (
    <LifecycleDialog
      api={api}
      title={t("departure." + mode)}
      description={t("departure.summary", {
        name: record.name,
        department: record.department,
        date: change.effectiveDate,
      })}
      action={t("departure." + mode)}
      dirty={form.formState.isDirty}
      stale={stale}
      close={close}
      submit={submit}
    >
      <p>
        {t("departure.check", {
          net: data.net,
          paid: data.paid,
          due: data.due,
        })}
      </p>
      {voucher && (
        <>
          <p className="text-sm text-muted-foreground">
            {t(adjust ? "departure.adjustHint" : "departure.paymentHint")}
          </p>
          {adjust && (
            <FormField
              label={t("departure.adjustmentFields.kind")}
              error={form.formState.errors.kind?.message}
            >
              <NativeSelect required {...form.register("kind")}>
                <NativeSelectOption value="">
                  {t("departure.chooseAdjustment")}
                </NativeSelectOption>
                {adjustmentKinds.map((k) => (
                  <NativeSelectOption key={k} value={k}>
                    {t("departure.adjustmentKinds." + k)}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </FormField>
          )}
          {(["day", "amount", "reference"] as const).map((key) => (
            <FormField
              key={key}
              label={t(
                (adjust && key !== "amount"
                  ? "departure.adjustmentFields."
                  : "departure.fields.") + key,
              )}
              error={form.formState.errors[key]?.message}
            >
              <Input
                type={key === "day" ? "date" : "text"}
                inputMode={key === "amount" ? "decimal" : undefined}
                required
                {...form.register(key)}
              />
            </FormField>
          ))}
        </>
      )}
      {!pay && (
        <FormField
          label={t(
            adjust ? "departure.adjustmentFields.note" : "departure.comment",
          )}
          error={form.formState.errors.note?.message}
        >
          <Textarea
            rows={3}
            maxLength={1000}
            required={mode === "return" || adjust}
            {...form.register("note")}
          />
        </FormField>
      )}
    </LifecycleDialog>
  );
}
