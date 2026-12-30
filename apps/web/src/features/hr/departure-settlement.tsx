import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  Check,
  CreditCard,
  Pencil,
  ReceiptText,
  RefreshCw,
  Undo2,
  X,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Alert } from "@/components/ui/alert";
import { EntityAvatar } from "@/components/shared/controls";
import {
  EditorDialog,
  ErrorBanner,
  Loading,
  ShortDate,
} from "@/features/identity/shared";
import { useScopeKey, type Actions } from "./runtime";
import type { Employee, Change } from "./lifecycle-contract";
import { settlement, type Settlement } from "./departure-contract";
import { SettlementEditor, SettlementDecision } from "./departure-forms";

export type SettlementMode = "edit" | "pay" | "adjust" | "approve" | "return";
export interface SettlementProps {
  api: Actions;
  change: Change;
  record: Employee;
  stale: boolean;
  close: () => void;
}

export function SettlementDialog(props: SettlementProps) {
  const { t } = useTranslation("hr");
  const { api, change, record, stale, close } = props;
  const scope = useScopeKey();
  const [mode, setMode] = useState<SettlementMode>();
  const { data, error, isPending, refetch } = useQuery({
    queryKey: ["hr-departure-settlement", scope, change.id, change.revision],
    queryFn: ({ signal }) =>
      api.request("settlementGet", { id: change.id }, settlement, signal),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  });
  const canEdit =
    data?.canEdit && api.can("settlementSave", "hr.settlement.save");
  const canPay = data?.canPay && api.can("settlementPay", "hr.settlement.pay");
  const canAdjust =
    change.status === "applied" &&
    data?.stage === "approved" &&
    api.can("settlementAdjust", "hr.settlement.adjust");
  const canReview =
    data?.stage === "pending" &&
    change.status === "ready" &&
    !data.own &&
    api.can("settlementReview", "hr.settlement.review");
  if (data && mode === "edit" && canEdit)
    return (
      <SettlementEditor {...props} data={data}>
        <SalaryBasis data={data} />
      </SettlementEditor>
    );
  if (
    data &&
    ((mode === "pay" && canPay) ||
      (mode === "adjust" && canAdjust) ||
      ((mode === "approve" || mode === "return") && canReview))
  )
    return <SettlementDecision {...props} data={data} mode={mode} />;
  return (
    <EditorDialog
      open
      wide
      title={t("departure.settlement")}
      description={t("departure.summary", {
        name: record.name,
        department: record.department,
        date: change.effectiveDate,
      })}
      onOpenChange={(v) => {
        if (!v) close();
      }}
    >
      <div className="grid min-w-0 gap-4 text-sm">
        {isPending && <Loading />}
        {error && (
          <>
            <ErrorBanner error={error} />
            <Button
              type="button"
              variant="outline"
              onClick={() => void refetch()}
            >
              <RefreshCw />
              {t("refresh")}
            </Button>
          </>
        )}
        {data && <SettlementDetails data={data} />}
        {stale && <Alert variant="destructive">{t("stale")}</Alert>}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" onClick={close}>
            <X />
            {t("back")}
          </Button>
          {canEdit && (
            <Button
              type="button"
              disabled={stale}
              onClick={() => setMode("edit")}
            >
              <Pencil />
              {t("departure.edit")}
            </Button>
          )}
          {canReview && (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={stale}
                onClick={() => setMode("return")}
              >
                <Undo2 />
                {t("departure.return")}
              </Button>
              <Button
                type="button"
                disabled={stale}
                onClick={() => setMode("approve")}
              >
                <Check />
                {t("departure.approve")}
              </Button>
            </>
          )}
          {canAdjust && (
            <Button
              type="button"
              variant="outline"
              disabled={stale}
              onClick={() => setMode("adjust")}
            >
              <ReceiptText />
              {t("departure.adjust")}
            </Button>
          )}
          {canPay && (
            <Button
              type="button"
              disabled={stale}
              onClick={() => setMode("pay")}
            >
              <CreditCard />
              {t("departure.pay")}
            </Button>
          )}
        </div>
      </div>
    </EditorDialog>
  );
}

function SalaryBasis({ data }: { data: Settlement }) {
  const { t } = useTranslation("hr");
  return (
    <div className="grid gap-1 text-sm">
      <h3 className="font-medium">{t("departure.salary")}</h3>
      {data.salaries.map((salary, i) => (
        <div key={i} className="flex flex-wrap gap-x-4 gap-y-1 wrap-anywhere">
          <span>{salary.day}</span>
          <span>{salary.payer}</span>
          <span>{salary.plan}</span>
          <span>
            {t("payplan.rates." + salary.basis)} {salary.standard}
          </span>
        </div>
      ))}
      {!data.salaries.length && (
        <p className="text-muted-foreground">{t("departure.noSalary")}</p>
      )}
      {data.trial && <p>{t("departure.trial", { amount: data.trial })}</p>}
    </div>
  );
}
function SettlementDetails({ data }: { data: Settlement }) {
  const { t } = useTranslation("hr");
  const paymentStage = data.due.startsWith("-")
    ? "negative"
    : data.due !== "0.00"
      ? data.payments.length
        ? "partial"
        : "unpaid"
      : data.payments.length
        ? "paid"
        : "none";
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Badge variant="secondary">
          {t("departure.settlementStages." + data.stage)}
        </Badge>
        {data.start && (
          <p>
            {t("departure.interval", {
              start: data.start,
              cutoff: data.cutoff,
            })}
          </p>
        )}
        {data.stage === "pending" && data.own && (
          <p>{t("departure.selfReview")}</p>
        )}
      </div>
      {!!data.reviewNote && (
        <Alert>{t("departure.reviewNote", { note: data.reviewNote })}</Alert>
      )}
      {data.stage === "stale" && (
        <Alert variant="destructive">{t("departure.changed")}</Alert>
      )}
      <SalaryBasis data={data} />
      <dl className="grid gap-3 sm:grid-cols-3">
        {(
          [
            "days",
            "minutes",
            "fullDays",
            "attendance",
            "differenceReason",
            "note",
          ] as const
        ).map(
          (field) =>
            data[field] && (
              <div
                key={field}
                className={
                  ["attendance", "differenceReason", "note"].includes(field)
                    ? "sm:col-span-3"
                    : ""
                }
              >
                <dt className="text-muted-foreground">
                  {t("departure.fields." + field)}
                </dt>
                <dd className="whitespace-pre-wrap wrap-anywhere">
                  {data[field]}
                </dd>
              </div>
            ),
        )}
      </dl>
      {!!data.lines.length && (
        <ul className="divide-y">
          {data.lines.map((line, index) => (
            <li key={index} className="grid gap-1 py-2 wrap-anywhere">
              <div className="flex flex-wrap gap-2">
                <Badge variant="outline">
                  {t("departure.kinds." + line.kind)}
                </Badge>
                <span>{line.name}</span>
                <strong className="ms-auto tabular-nums">
                  {t("departure.money", { amount: line.amount })}
                </strong>
              </div>
              <p className="flex flex-wrap gap-x-4 text-muted-foreground">
                {(["period", "quantity", "unitPrice", "source"] as const).map(
                  (field) =>
                    line[field] && (
                      <span key={field}>
                        {t("departure.fields." + field)} {line[field]}
                      </span>
                    ),
                )}
              </p>
            </li>
          ))}
        </ul>
      )}
      {data.revision > 0 && (
        <dl className="grid grid-cols-2 gap-3 rounded-md bg-muted p-3 sm:grid-cols-5">
          {(["gross", "deduction", "net", "paid", "due"] as const).map(
            (field) => (
              <div key={field}>
                <dt className="text-muted-foreground">
                  {t("departure.totals." + field)}
                </dt>
                <dd className="font-medium tabular-nums wrap-anywhere">
                  {data[field]}
                </dd>
              </div>
            ),
          )}
        </dl>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-medium">{t("departure.payments")}</h3>
        {(data.stage === "approved" || data.payments.length > 0) && (
          <Badge
            variant={paymentStage === "negative" ? "destructive" : "outline"}
          >
            {t("departure.paymentStages." + paymentStage)}
          </Badge>
        )}
      </div>
      <p className="text-muted-foreground">{t("departure.paymentHint")}</p>
      {!!data.payments.length && (
        <ul className="grid gap-2">
          {data.payments.map((payment, index) => (
            <li key={index} className="flex flex-wrap gap-x-4 wrap-anywhere">
              <span>{payment.day}</span>
              <span>{t("departure.money", { amount: payment.amount })}</span>
              <span>{payment.reference}</span>
            </li>
          ))}
        </ul>
      )}
      {!!data.adjustments.length && (
        <section className="grid gap-2">
          <h3 className="font-medium">{t("departure.adjustments")}</h3>
          <p className="text-muted-foreground">{t("departure.adjustHint")}</p>
          <ul className="grid gap-2">
            {data.adjustments.map((v, index) => (
              <li key={index} className="grid gap-1 wrap-anywhere">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant="outline">
                    {t("departure.adjustmentKinds." + v.kind)}
                  </Badge>
                  <span>{v.day}</span>
                  <span>{t("departure.money", { amount: v.amount })}</span>
                  <span>{v.reference}</span>
                  <span>{v.actor}</span>
                  <ShortDate value={v.at} />
                </div>
                <p className="whitespace-pre-wrap">{v.note}</p>
              </li>
            ))}
          </ul>
        </section>
      )}
      {!!data.history.length && (
        <section className="grid gap-2">
          <h3 className="font-medium">{t("departure.history")}</h3>
          <ul className="grid gap-2">
            {data.history.map((log, i) => (
              <li
                key={i}
                className="flex flex-wrap items-center gap-2 wrap-anywhere"
              >
                <EntityAvatar
                  name={log.actor}
                  size="sm"
                  seed={log.actor.codePointAt(0)}
                />
                {log.actor}
                <span>{t("departure.logs." + log.action)}</span>
                <ShortDate value={log.at} />
                {log.note && <span>{log.note}</span>}
              </li>
            ))}
          </ul>
        </section>
      )}
    </>
  );
}
