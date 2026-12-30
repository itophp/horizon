import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Alert } from "@/components/ui/alert";
import { Checkbox } from "@/components/ui/checkbox";
import { Textarea } from "@/components/ui/textarea";
import { ack } from "./contract";
import { versionOf, type Change, type Employee } from "./lifecycle-contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import type { Actions } from "./runtime";

export type DepartureMode = "apply" | "departureRemove" | "departureReconcile";
export function canRemove(api: Actions, change: Change) {
  const w = change.wecom;
  return (
    !!w?.target &&
    (w.state === "pending" || w.state === "failed") &&
    api.can("departureRemove", "hr.departure.remove")
  );
}
export function DepartureAction({
  mode,
  api,
  change,
  record,
  stale,
  close,
}: {
  mode: DepartureMode;
  api: Actions;
  change: Change;
  record: Employee;
  stale: boolean;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const { wecom } = change;
  const reconcile = mode === "departureReconcile";
  const removing = !reconcile && canRemove(api, change);
  const form = useForm({
    resolver: zodResolver(
      z.object({
        mailboxChecked: z.boolean(),
        decision: reconcile ? z.string().min(1, "required") : z.string(),
        note: reconcile ? z.string().trim().min(1, "required") : z.string(),
      }),
    ),
    defaultValues: { mailboxChecked: false, decision: "", note: "" },
  });
  const checked = useWatch({ control: form.control, name: "mailboxChecked" });
  const submit = form.handleSubmit(({ mailboxChecked, decision, note }) =>
    api.run(mode, async (signal) => {
      const input: Record<string, unknown> = versionOf(change);
      if (reconcile) Object.assign(input, { decision, note });
      else if (removing && mailboxChecked)
        Object.assign(input, { mailboxChecked, wecomTarget: wecom?.target });
      await api.request(mode, input, ack, signal, true);
      close();
      await api.emit("reload");
    }),
  );
  const action =
    mode === "apply"
      ? removing && checked
        ? "applyRemove"
        : "applyPending"
      : reconcile
        ? "reconcile"
        : "remove";
  return (
    <LifecycleDialog
      api={api}
      title={t("departure." + (mode === "apply" ? "confirm" : action))}
      description={t("departure.summary", {
        name: record.name,
        department: record.department,
        date: change.effectiveDate,
      })}
      action={t("departure." + action)}
      dirty={form.formState.isDirty}
      stale={stale}
      blocked={mode === "departureRemove" && !checked}
      danger={!reconcile}
      close={close}
      submit={submit}
    >
      <dl className="grid gap-2 text-sm">
        {[
          [t("fields.employeeNo"), record.employeeNo],
          [t("departure.lastWorkingDay"), change.details.lastWorkingDay],
          [t("departure.approvalNo"), change.approval.externalNo],
          [
            t("departure.settlementStage"),
            change.settlementStage &&
              t("departure.settlementStages." + change.settlementStage),
          ],
          [
            t("departure.wecomState"),
            wecom?.member &&
              t("departure.target", {
                member: wecom.member,
                company: wecom.company,
              }),
          ],
          [t("departure.successor"), change.tasks.duties?.successorName],
        ].map(
          ([label, value]) =>
            value && (
              <div key={label} className="flex flex-wrap justify-between gap-2">
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="wrap-anywhere">{value}</dd>
              </div>
            ),
        )}
      </dl>
      {mode === "apply" && (
        <p className="text-sm">
          {t("departure.outstanding", {
            total: Object.values(change.tasks).filter((item) => !item.result)
              .length,
          })}
        </p>
      )}
      {reconcile ? (
        <>
          <p className="text-sm">{t("departure.verifyHint")}</p>
          <FormField
            label={t("departure.decision")}
            error={form.formState.errors.decision?.message}
          >
            <NativeSelect required {...form.register("decision")}>
              <NativeSelectOption value="">
                {t("departure.choose")}
              </NativeSelectOption>
              <NativeSelectOption value="verified">
                {t("departure.verified")}
              </NativeSelectOption>
              {wecom?.issue === "unlinked" && wecom.state === "pending" && (
                <NativeSelectOption value="notApplicable">
                  {t("departure.notApplicable")}
                </NativeSelectOption>
              )}
              {(wecom?.state === "unknown" || wecom?.state === "sending") && (
                <NativeSelectOption value="retry">
                  {t("departure.retry")}
                </NativeSelectOption>
              )}
            </NativeSelect>
          </FormField>
          <FormField
            label={t("departure.evidence")}
            error={form.formState.errors.note?.message}
          >
            <Textarea
              required
              rows={3}
              maxLength={1000}
              {...form.register("note")}
            />
          </FormField>
        </>
      ) : removing ? (
        <>
          <Alert variant="destructive">{t("departure.mailbox")}</Alert>
          <Controller
            name="mailboxChecked"
            control={form.control}
            render={({ field }) => (
              <label className="flex items-start gap-2 text-sm">
                <Checkbox
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
                {t("departure.attest")}
              </label>
            )}
          />
        </>
      ) : null}
      {mode === "apply" && !(removing && checked) && (
        <Alert>{t("departure.pendingHint")}</Alert>
      )}
    </LifecycleDialog>
  );
}
