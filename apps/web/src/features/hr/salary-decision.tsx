import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Textarea } from "@/components/ui/textarea";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import { ShortDate } from "@/features/identity/shared";
import type { Actions } from "./runtime";
import type { Profile, SalaryRecord } from "./salary-contract";
export type SalaryDecision = {
  mode: "approve" | "reject" | "apply";
  record: SalaryRecord;
};
export function Comparison({
  person,
  row,
}: {
  person: Profile;
  row: SalaryRecord;
}) {
  const { t } = useTranslation("hr");
  const prior = person.history.find(
    (old) => old.id === String(row.snapshot.previousId),
  );
  return (
    <div className="grid min-w-0 gap-2 text-sm">
      <div className="grid gap-2 sm:grid-cols-2">
        {[prior, row].map(
          (item) =>
            item && (
              <section
                key={item.id}
                className="grid content-start gap-2 rounded-lg border p-3 tabular-nums"
              >
                <h4 className="font-medium">
                  {t(item === row ? "salary.proposed" : "salary.previous")}
                  {t("salary.separator")}
                  {t("salary.planVersion", {
                    name: item.plan,
                    version: item.planVersion,
                  })}
                </h4>
                <p className="text-muted-foreground">
                  {item.snapshot.job}
                  {t("salary.separator")}
                  {t("payplan.incentives." + item.incentive)}
                </p>
                <dl className="grid gap-1">
                  <div className="flex flex-wrap justify-between gap-2">
                    <dt>{t("salary.rates." + item.basis)}</dt>
                    <dd className="font-medium">{item.snapshot.standard}</dd>
                  </div>
                  {item.snapshot.target && (
                    <div className="flex flex-wrap justify-between gap-2">
                      <dt>{t("salary.target")}</dt>
                      <dd>{item.snapshot.target}</dd>
                    </div>
                  )}
                  {item.snapshot.fixed.map((line) => (
                    <div
                      key={line.code}
                      className="flex flex-wrap justify-between gap-2"
                    >
                      <dt>{t("salary.itemAmount", { name: line.name })}</dt>
                      <dd>{line.amount}</dd>
                    </div>
                  ))}
                </dl>
              </section>
            ),
        )}
      </div>
      {prior && (
        <p>
          {row.snapshot.delta
            ? t("salary.delta", { value: row.snapshot.delta })
            : t("salary.otherBasis")}
        </p>
      )}
      {row.snapshot.reason && (
        <p className="break-words">
          {t("salary.reason")}
          {t("salary.separator")}
          {row.snapshot.reason}
        </p>
      )}
    </div>
  );
}

const decision = z.object({ note: z.string().trim().max(1000) });
export function Decision({
  api,
  person,
  session,
  stale,
  close,
}: {
  api: Actions;
  person: Profile;
  session: SalaryDecision;
  stale: boolean;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(decision),
    defaultValues: { note: "" },
  });
  const { mode, record } = session;
  const event = mode === "apply" ? "apply" : "decide";
  const submit = form.handleSubmit((v) =>
    api.run(event, async (signal) => {
      await api.request(
        event,
        {
          id: record.id,
          revision: record.revision,
          ...(mode === "apply"
            ? {}
            : { approve: mode === "approve", note: v.note }),
        },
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
      wide
      title={t("salary.case", {
        name: person.name,
        number: person.employeeNo,
        payer: person.payer,
      })}
      description={t("salary.decision")}
      action={t("salary." + mode)}
      danger={mode === "reject"}
      api={api}
      stale={stale}
      dirty={form.formState.isDirty}
      close={close}
      submit={submit}
    >
      <p>
        {t("payplan.effectiveDate")}
        {t("salary.separator")}
        <ShortDate value={record.day} />
        {t("salary.separator")}
        {t("salary.kinds." + record.kind)}
      </p>
      <Comparison person={person} row={record} />
      {mode !== "apply" && (
        <FormField
          label={t("payplan.note")}
          error={form.formState.errors.note?.message}
        >
          <Textarea maxLength={1000} {...form.register("note")} />
        </FormField>
      )}
    </LifecycleDialog>
  );
}
