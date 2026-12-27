import { useTranslation } from "react-i18next";
import type { Trial } from "./payplan-schema";

function formula(
  rate: string,
  quantity: string | undefined,
  unit: string,
  fullDays?: string,
) {
  if (unit === "amount") return rate;
  const denominator =
    unit === "monthly"
      ? fullDays
      : unit === "hourly" || unit === "hour"
        ? "60"
        : "";
  return `${rate} × ${quantity}${denominator ? ` ÷ ${denominator}` : ""}`;
}

export function PayPlanTrial({
  trial,
  basis,
  items,
}: {
  trial: Trial;
  basis: string;
  items: { code: string; name: string; unit: string }[];
}) {
  const { t } = useTranslation("hr");
  const { sample } = trial;
  return (
    <section className="grid min-w-0 gap-3 text-sm">
      <h3 className="font-medium">{t("payplan.trial")}</h3>
      <p className="text-muted-foreground">{t("payplan.sampleHint")}</p>
      <dl className="grid gap-2 rounded-lg border p-3 tabular-nums">
        <div className="flex flex-wrap justify-between gap-2">
          <dt>
            {t("payplan.sampleLine", {
              name: t("payplan.base"),
              formula: formula(
                sample.rate,
                sample.quantity,
                basis,
                sample.fullDays,
              ),
            })}
          </dt>
          <dd>{t("payplan.total", { amount: trial.base })}</dd>
        </div>
        {items.map((item, i) => {
          const line = sample.lines[i];
          return (
            <div
              key={item.code}
              className="flex flex-wrap justify-between gap-2"
            >
              <dt className="break-all">
                {t("payplan.sampleLine", {
                  name: item.name,
                  formula: formula(line.rate, line.quantity, item.unit),
                })}
              </dt>
              <dd>{t("payplan.total", { amount: trial.amounts[i] })}</dd>
            </div>
          );
        })}
        <div className="grid gap-3 border-t pt-3 sm:grid-cols-2">
          {(["gross", "deduction", "net", "employer"] as const).map((key) => (
            <div key={key}>
              <dt className="text-muted-foreground">{t("payplan." + key)}</dt>
              <dd className="text-base font-medium">
                {t("payplan.total", { amount: trial[key] })}
              </dd>
            </div>
          ))}
        </div>
      </dl>
    </section>
  );
}
