import { formatDate } from "@/lib/format";
import { useTranslation } from "react-i18next";
import { Plus, Trash2, X } from "lucide-react";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Contacts, Related, type ControlProps } from "./control-references";
import { ApprovalDatePicker } from "./date-picker";
import { replaceAt, type Field } from "./design";

type Data = Record<string, unknown>;
function object(value: unknown): Data {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Data)
    : {};
}
const bankNames = [
  "bankAlias",
  "bankAliasCode",
  "province",
  "provinceCode",
  "city",
  "cityCode",
  "bankBranchName",
  "bankBranchID",
] as const;
const locationNames = ["title", "address", "latitude", "longitude"] as const;
const rangeTypes = ["duration", "vacation", "business_trip", "out", "overtime"];
export const isExtended = (type: string) =>
  [
    ...rangeTypes,
    "member",
    "department",
    "related",
    "location",
    "tips",
    "bank",
    "punch",
    "shift",
  ].includes(type);

function inputLabel(type: Field["type"], key: string) {
  if (type === "punch" && key === "time") return "control.punchTime";
  if (type === "shift" && key === "date") return "control.shiftDate";
  return "control." + key;
}
function Instructions({ field }: { field: Field }) {
  return (
    <p className="whitespace-pre-wrap">
      {field.hint}{" "}
      {field.linkURL && /^https?:\/\//i.test(field.linkURL) && (
        <a
          className="text-primary underline"
          href={field.linkURL}
          target="_blank"
          rel="noopener noreferrer"
        >
          {field.linkTitle}
        </a>
      )}
    </p>
  );
}
function dayRows(data: Data) {
  return Array.isArray(data.days) ? data.days.map(object) : [];
}

export function ExtendedInput(
  props: ControlProps & {
    update: (value: unknown) => void;
    simulation?: boolean;
  },
) {
  const { field: f, value, update, simulation } = props;
  const { t } = useTranslation("approval");
  if (f.type === "tips") return <Instructions field={f} />;
  if (f.type === "member" || f.type === "department")
    return <Contacts {...props} />;
  if (f.type === "related") return <Related {...props} />;
  const v = object(value),
    bank = object(v.bank);
  const days = dayRows(v);
  function change(delta: Data) {
    const data = { ...v, ...delta };
    for (const k of Object.keys(data))
      if (data[k] === undefined || data[k] === "") delete data[k];
    update(Object.keys(data).length ? data : undefined);
  }
  function input(k: string, type = "text", data = v, save = change) {
    const label = t(inputLabel(f.type, k));
    if (type === "date" || type === "datetime")
      return (
        <div
          className="grid min-w-0 content-start gap-1 text-sm font-medium"
          key={k}
        >
          {label}
          <ApprovalDatePicker
            label={label}
            type={type}
            value={data[k]}
            onChange={(next) => save({ [k]: next })}
          />
        </div>
      );
    return (
      <Label className="grid content-start gap-1" key={k}>
        {label}
        <Input
          type={type}
          value={String(data[k] ?? "")}
          onChange={(e) =>
            save({
              [k]:
                type === "number"
                  ? e.target.value
                    ? e.target.valueAsNumber
                    : undefined
                  : e.target.value,
            })
          }
        />
      </Label>
    );
  }
  function setDays(next: Data[]) {
    change({ days: next.length ? next : undefined, seconds: undefined });
  }
  return (
    <div className="grid gap-3 rounded-lg border p-3 sm:grid-cols-2">
      {(f.type === "punch" || f.type === "shift") && f.hint && (
        <p className="col-span-full text-sm text-muted-foreground">{f.hint}</p>
      )}
      {f.type === "punch" && (
        <>
          {input("time", "datetime")}
          <Label className="grid content-start gap-1">
            {t("control.direction")}
            <ChoiceSelect
              aria-label={t("control.direction")}
              value={typeof v.direction === "string" ? v.direction : null}
              options={[
                { value: "in", label: t("control.clockIn") },
                { value: "out", label: t("control.clockOut") },
              ]}
              onChange={(direction) => change({ direction })}
            />
          </Label>
          {input("reason")}
        </>
      )}
      {f.type === "shift" && (
        <>
          {input("date", "date")}
          {input("from")}
          {input("to")}
          {input("reason")}
        </>
      )}
      {f.type === "location" &&
        locationNames.map((k) =>
          input(k, "text", v, (d) =>
            change({ ...d, time: Math.floor(Date.now() / 1000) }),
          ),
        )}
      {f.type === "bank" && (
        <>
          <Label className="grid gap-1">
            {t("control.accountType")}
            <ChoiceSelect
              aria-label={t("control.accountType")}
              value={v.accountType ? String(v.accountType) : null}
              options={[
                { value: "1", label: t("control.corporate") },
                { value: "2", label: t("control.personal") },
              ]}
              onChange={(x) => change({ accountType: Number(x) })}
            />
          </Label>
          {input("accountName")}
          {input("accountNumber")}
          {bankNames.map((k) =>
            input(
              k,
              k === "cityCode" || k === "provinceCode" ? "number" : "text",
              bank,
              (d) => change({ bank: { ...bank, ...d } }),
            ),
          )}
          {input("remark")}
        </>
      )}
      {rangeTypes.includes(f.type) && (
        <>
          {f.type !== "vacation" && f.unit && !!f.perDaySeconds && (
            <p className="col-span-full text-sm text-muted-foreground">
              {t("control.durationSettings", {
                unit: t(f.unit),
                seconds: f.perDaySeconds,
                days: t(
                  f.workdays ? "control.workdays" : "control.naturalDays",
                ),
              })}
            </p>
          )}
          {f.type === "vacation" && (
            <>
              <Label className="grid gap-1">
                {t("control.leaveKey")}
                {f.options?.length ? (
                  <ChoiceSelect
                    aria-label={t("control.leaveKey")}
                    value={String(v.leaveKey ?? "") || null}
                    options={f.options.map((o) => ({
                      value: o.key,
                      label: o.label,
                    }))}
                    onChange={(key) => change({ leaveKey: key })}
                  />
                ) : (
                  <span className="text-muted-foreground">
                    {t(
                      simulation
                        ? "control.leaveSimulation"
                        : "control.chooseDepartment",
                    )}
                  </span>
                )}
              </Label>
              <Label className="grid gap-1">
                {t("unit")}
                <ChoiceSelect
                  aria-label={t("unit")}
                  value={String(v.unit ?? "") || null}
                  options={["day", "hour"].map((unit) => ({
                    value: unit,
                    label: t(unit),
                  }))}
                  onChange={(unit) => change({ unit })}
                />
              </Label>
            </>
          )}
          {input("begin", "datetime")}
          {input("end", "datetime")}
          {(f.unit === "day" || v.unit === "day") && (
            <p className="text-sm text-muted-foreground">
              {t("control.halfday")}
            </p>
          )}
          {!days.length && input("seconds", "number")}
          {days.map((row, i) => (
            <div
              className="col-span-full flex flex-wrap items-end gap-2"
              key={i}
            >
              {(["date", "seconds"] as const).map((k) =>
                input(k, k === "date" ? "date" : "number", row, (d) =>
                  setDays(replaceAt(days, i, { ...row, ...d })),
                ),
              )}
              <Button
                type="button"
                size="icon-sm"
                variant="ghost"
                aria-label={t("removeRow", { index: i + 1 })}
                onClick={() => setDays(days.filter((_, n) => n !== i))}
              >
                <Trash2 />
              </Button>
            </div>
          ))}
          {f.type !== "duration" && (
            <Button
              type="button"
              className="self-end"
              disabled={!!v.seconds}
              variant="outline"
              onClick={() => setDays([...days, {}])}
            >
              <Plus />
              {t("control.addDay")}
            </Button>
          )}
        </>
      )}
      {value != null && (
        <Button
          className="w-fit"
          type="button"
          variant="ghost"
          onClick={() => update(undefined)}
        >
          <X />
          {f.type === "punch" || f.type === "shift"
            ? t("control.clear", { label: f.label })
            : t("rule.clear")}
        </Button>
      )}
    </div>
  );
}

export function ExtendedValue(props: ControlProps) {
  const { field: f, value } = props;
  const { t, i18n } = useTranslation("approval");
  if (f.type === "tips") return <Instructions field={f} />;
  if (f.type === "member" || f.type === "department")
    return <Contacts {...props} />;
  if (f.type === "related") return <Related {...props} />;
  const v = object(value);
  const line = (key: string, text: unknown) =>
    text == null || text === "" ? null : (
      <div key={key} className="flex flex-wrap gap-2">
        <span className="text-muted-foreground">
          {t(inputLabel(f.type, key))}
        </span>
        {String(text)}
      </div>
    );
  if (f.type === "punch")
    return (
      <>
        {line(
          "time",
          typeof v.time === "string" ? v.time.replace("T", " ") : undefined,
        )}
        {line(
          "direction",
          v.direction === "in"
            ? t("control.clockIn")
            : v.direction === "out"
              ? t("control.clockOut")
              : undefined,
        )}
        {line("reason", v.reason)}
      </>
    );
  if (f.type === "shift")
    return (
      <>
        {line("date", v.date)}
        {line("from", v.from)}
        {line("to", v.to)}
        {line("reason", v.reason)}
      </>
    );
  if (f.type === "bank") {
    const number = String(v.accountNumber ?? "");
    return (
      <>
        {line(
          "accountType",
          v.accountType === 1
            ? t("control.corporate")
            : v.accountType === 2
              ? t("control.personal")
              : "",
        )}
        {line("accountName", v.accountName)}
        {line(
          "accountNumber",
          number ? "****" + (number.length > 4 ? number.slice(-4) : "") : "",
        )}
        {bankNames.map((k) => line(k, object(v.bank)[k]))}
        {line("remark", v.remark)}
      </>
    );
  }
  if (f.type === "location")
    return (
      <>
        {locationNames.map((k) => line(k, v[k]))}
        {typeof v.time === "number" &&
          Number.isFinite(new Date(v.time * 1000).getTime()) &&
          line(
            "time",
            formatDate(new Date(v.time * 1000).toISOString(), i18n.language),
          )}
      </>
    );
  return (
    <>
      {f.type === "vacation" &&
        line(
          "leaveKey",
          f.options?.find((o) => o.key === v.leaveKey)?.label ??
            t("unavailableValue"),
        )}
      {(f.unit || v.unit === "day" || v.unit === "hour") && (
        <span>{t((f.unit ?? v.unit) === "day" ? "day" : "hour")}</span>
      )}
      {line("begin", v.begin)}
      {line("end", v.end)}
      {line("seconds", v.seconds)}
      {dayRows(v).map((day, i) => (
        <div className="border-s ps-2" key={i}>
          {line("date", day.date)}
          {line("seconds", day.seconds)}
        </div>
      ))}
    </>
  );
}
