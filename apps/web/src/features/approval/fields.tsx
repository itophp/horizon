import {
  Type,
  AlignLeft,
  Hash,
  CircleDollarSign,
  Sigma,
  Calendar,
  CalendarClock,
  Timer,
  CircleDot,
  ListChecks,
  UserRound,
  Network,
  MapPin,
  Paperclip,
  Image,
  Link2,
  Table2,
  Info,
  Phone,
  CreditCard,
  TreePalm,
  Plane,
  MapPinCheck,
  Clock3,
  AlarmClock,
  CalendarSync,
  SlidersHorizontal,
  LayoutGrid,
} from "lucide-react";
import { Conditions } from "./conditions";
import { useState } from "react";
const icons = {
  text: Type,
  textarea: AlignLeft,
  number: Hash,
  money: CircleDollarSign,
  formula: Sigma,
  date: Calendar,
  datetime: CalendarClock,
  duration: Timer,
  single: CircleDot,
  multi: ListChecks,
  member: UserRound,
  department: Network,
  location: MapPin,
  file: Paperclip,
  image: Image,
  related: Link2,
  table: Table2,
  tips: Info,
  phone: Phone,
  bank: CreditCard,
  vacation: TreePalm,
  business_trip: Plane,
  out: MapPinCheck,
  overtime: Clock3,
  punch: AlarmClock,
  shift: CalendarSync,
};
import { ArrowDown, ArrowUp, Plus, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { replaceAt, simpleTypes, type Field } from "./design";

export function RowActions<T>({
  rows,
  index,
  onChange,
}: {
  rows: T[];
  index: number;
  onChange: (rows: T[]) => void;
}) {
  const { t } = useTranslation("approval");
  function move(delta: number) {
    const next = [...rows];
    next.splice(index + delta, 0, ...next.splice(index, 1));
    onChange(next);
  }
  return (
    <div className="flex items-center gap-1">
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t("up")}
        disabled={index === 0}
        onClick={() => move(-1)}
      >
        <ArrowUp />
      </Button>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t("down")}
        disabled={index === rows.length - 1}
        onClick={() => move(1)}
      >
        <ArrowDown />
      </Button>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t("remove")}
        onClick={() => onChange(rows.filter((_, i) => i !== index))}
      >
        <Trash2 />
      </Button>
    </div>
  );
}

const library = Object.keys(icons) as Field["type"][];
const groups = [
  { name: "basicControls", types: library.slice(0, 12) },
  { name: "moreControls", types: library.slice(12, 20) },
  { name: "attendance", types: library.slice(20, 24) },
  { name: "preset", types: library.slice(24) },
];
const attendanceLabels: Partial<Record<Field["type"], string>> = {
  business_trip: "出差",
  out: "外出",
  overtime: "加班",
};
const fixedAttendance = (type: Field["type"]) =>
  type === "vacation" || !!attendanceLabels[type];
function needsAttendanceUpdate(row: Field) {
  const label = attendanceLabels[row.type];
  return (
    fixedAttendance(row.type) &&
    (!row.required ||
      !!row.requiredWhen ||
      row.print === false ||
      !!row.hint ||
      (!!label && row.label !== label))
  );
}
function typedField(row: Field, type: Field["type"]): Field {
  const base = {
    key: row.key,
    label: row.label,
    required: row.required,
    requiredWhen: row.requiredWhen,
    requiredHint: row.requiredHint,
    hint: row.hint,
    print: row.print,
  };
  if (type === "table") return { ...base, type, children: [] };
  if (type === "single" || type === "multi")
    return { ...base, type, options: [] };
  if (type === "tips")
    return { ...base, type, required: false, requiredWhen: undefined };
  if (fixedAttendance(type))
    return {
      key: row.key,
      type,
      label: attendanceLabels[type] ?? row.label,
      required: true,
      print: true,
      ...(type === "vacation" ? {} : { unit: "hour" as const }),
    };
  if (type === "duration") return { ...base, type, unit: "hour" };
  return { ...base, type };
}

export function Fields({
  rows,
  onChange,
  disabled = false,
  nested = false,
}: {
  rows: Field[];
  onChange: (rows: Field[]) => void;
  disabled?: boolean;
  nested?: boolean;
}) {
  const { t } = useTranslation("approval");
  const [expanded, setExpanded] = useState<string>();
  const [show, setShow] = useState(!rows.length);
  const choices = nested
    ? simpleTypes.filter(
        (type) =>
          ![
            "vacation",
            "business_trip",
            "out",
            "overtime",
            "punch",
            "shift",
          ].includes(type),
      )
    : library;
  function add(type: Field["type"]) {
    const key = "f_" + crypto.randomUUID().replaceAll("-", "");
    const next = typedField(
      { key, type: "text", label: "", required: false },
      type,
    );
    onChange([...rows, next]);
    setShow(false);
    setExpanded(
      [
        "single",
        "multi",
        "duration",
        "location",
        "business_trip",
        "out",
        "overtime",
        "formula",
        "tips",
        "department",
        "member",
      ].includes(type)
        ? key
        : undefined,
    );
  }
  return (
    <div className="space-y-3">
      {rows.map((row, index) => {
        const change = (next: Field) => onChange(replaceAt(rows, index, next));
        const Icon = icons[row.type];
        const options = row.options ?? [];
        return (
          <div key={row.key} className="rounded-xl border bg-background p-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="flex size-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
                <Icon className="size-4" />
              </span>
              <Input
                className="min-w-32 flex-1"
                aria-label={t("fieldName")}
                placeholder={t("fieldName")}
                value={row.label}
                readOnly={!!attendanceLabels[row.type]}
                onChange={(e) => change({ ...row, label: e.target.value })}
              />
              <ChoiceSelect
                aria-label={t("type")}
                value={row.type}
                options={choices.map((value) => ({
                  value,
                  label: t(`fields.${value}`),
                }))}
                onChange={(value) => {
                  if (value === row.type) return;
                  change(typedField(row, value as Field["type"]));
                  setExpanded(row.key);
                }}
              />
              <Label className="px-1">
                <Checkbox
                  disabled={
                    !!row.requiredWhen ||
                    row.type === "tips" ||
                    fixedAttendance(row.type)
                  }
                  checked={row.required}
                  onCheckedChange={(value) =>
                    change({ ...row, required: value === true })
                  }
                />
                {t("required")}
              </Label>
              {row.requiredWhen && (
                <span className="text-xs font-medium text-primary">
                  {t("rule.whenRequired")}
                </span>
              )}
              <Button
                type="button"
                size="icon-sm"
                variant={expanded === row.key ? "secondary" : "ghost"}
                aria-label={t("fieldSettings")}
                aria-expanded={expanded === row.key}
                onClick={() =>
                  setExpanded(expanded === row.key ? undefined : row.key)
                }
              >
                <SlidersHorizontal />
              </Button>
              <RowActions rows={rows} index={index} onChange={onChange} />
            </div>
            {needsAttendanceUpdate(row) && (
              <div className="mt-2 space-y-2">
                <p className="text-sm text-muted-foreground">
                  {t("control.adjustAttendance")}
                </p>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() =>
                    change({
                      ...row,
                      label: attendanceLabels[row.type] ?? row.label,
                      required: true,
                      requiredWhen: undefined,
                      requiredHint: undefined,
                      hint: undefined,
                      print: true,
                    })
                  }
                >
                  {t("control.useAttendance")}
                </Button>
              </div>
            )}
            {row.type === "tips" && (row.required || !!row.requiredWhen) && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() =>
                  change({
                    ...row,
                    required: false,
                    requiredWhen: undefined,
                    requiredHint: undefined,
                  })
                }
              >
                {t("control.optionalTips")}
              </Button>
            )}
            {["formula", "punch", "shift", "phone"].includes(row.type) && (
              <p className="mt-2 text-sm text-muted-foreground">
                {t("control.designOnly", { label: t(`fields.${row.type}`) })}
              </p>
            )}
            {expanded === row.key && (
              <div className="mt-3 space-y-3 border-t pt-3">
                {!nested &&
                  !fixedAttendance(row.type) &&
                  row.type !== "tips" && (
                    <>
                      <Conditions
                        label={t("rule.whenRequired")}
                        rule={row.requiredWhen}
                        disabled={disabled}
                        fields={rows.filter((f) => f.key !== row.key)}
                        onChange={(requiredWhen) =>
                          change({
                            ...row,
                            required: false,
                            requiredWhen,
                            requiredHint: requiredWhen
                              ? row.requiredHint
                              : undefined,
                          })
                        }
                      />
                      {row.requiredWhen && (
                        <Input
                          placeholder={t("rule.hint")}
                          aria-label={t("rule.hint")}
                          value={row.requiredHint ?? ""}
                          onChange={(e) =>
                            change({ ...row, requiredHint: e.target.value })
                          }
                        />
                      )}
                    </>
                  )}
                <div className="flex flex-wrap items-center gap-4">
                  {!fixedAttendance(row.type) && (
                    <>
                      <Input
                        className="min-w-40 flex-1"
                        aria-label={
                          row.type === "tips"
                            ? t("control.instructions")
                            : t("prompt")
                        }
                        placeholder={
                          row.type === "tips"
                            ? t("control.instructions")
                            : t("prompt")
                        }
                        value={row.hint ?? ""}
                        onChange={(e) =>
                          change({ ...row, hint: e.target.value })
                        }
                      />
                      <Label>
                        <Checkbox
                          checked={row.print ?? true}
                          onCheckedChange={(v) =>
                            change({ ...row, print: v === true })
                          }
                        />
                        {t("print")}
                      </Label>
                    </>
                  )}
                  {row.type === "location" && (
                    <ChoiceSelect
                      aria-label={t("control.distance")}
                      placeholder={t("control.distance")}
                      value={row.distance ? String(row.distance) : null}
                      options={[100, 200, 300].map((d) => ({
                        label: t("control.meters", { count: d }),
                        value: String(d),
                      }))}
                      onChange={(v) => change({ ...row, distance: Number(v) })}
                    />
                  )}
                  {row.type === "tips" &&
                    (["linkTitle", "linkURL"] as const).map((k) => (
                      <Label key={k}>
                        {t(`control.${k}`)}
                        <Input
                          value={row[k] ?? ""}
                          onChange={(e) =>
                            change({ ...row, [k]: e.target.value })
                          }
                        />
                      </Label>
                    ))}
                  {(row.type === "member" || row.type === "department") && (
                    <Label>
                      <Checkbox
                        checked={!!row.multiple}
                        onCheckedChange={(v) =>
                          change({ ...row, multiple: v === true })
                        }
                      />
                      {t("multiple")}
                    </Label>
                  )}
                  {(row.type === "duration" ||
                    !!attendanceLabels[row.type]) && (
                    <>
                      <Label>
                        {t("control.perDay")}
                        <Input
                          type="number"
                          min={1}
                          max={86400}
                          value={row.perDaySeconds ?? ""}
                          onChange={(e) =>
                            change({
                              ...row,
                              perDaySeconds: e.target.value
                                ? Number(e.target.value)
                                : undefined,
                            })
                          }
                        />
                      </Label>
                      <Label>
                        <Checkbox
                          checked={!!row.workdays}
                          onCheckedChange={(v) =>
                            change({ ...row, workdays: v === true })
                          }
                        />
                        {t("control.workdays")}
                      </Label>
                      <ChoiceSelect
                        aria-label={t("unit")}
                        value={row.unit ?? null}
                        options={["day", "hour"].map((value) => ({
                          value,
                          label: t(value),
                        }))}
                        onChange={(v) =>
                          change({ ...row, unit: v as "day" | "hour" })
                        }
                      />
                    </>
                  )}
                  {nested &&
                    (row.type === "number" || row.type === "money") && (
                      <Label>
                        <Checkbox
                          checked={
                            row.calcRole ===
                            (row.type === "number" ? "quantity" : "unitPrice")
                          }
                          onCheckedChange={(v) =>
                            change({
                              ...row,
                              calcRole:
                                v === true
                                  ? row.type === "number"
                                    ? "quantity"
                                    : "unitPrice"
                                  : undefined,
                            })
                          }
                        />
                        {t(
                          row.type === "number"
                            ? "quantityRole"
                            : "unitPriceRole",
                        )}
                      </Label>
                    )}
                </div>
                {row.type === "formula" && (
                  <Input
                    aria-label={t("expression")}
                    placeholder={t("expression")}
                    value={row.expression ?? ""}
                    onChange={(e) =>
                      change({ ...row, expression: e.target.value })
                    }
                  />
                )}
                {(row.type === "single" || row.type === "multi") && (
                  <>
                    {options.map((option, i) => (
                      <div className="flex items-center gap-2" key={option.key}>
                        <Input
                          aria-label={t("option")}
                          placeholder={t("option")}
                          value={option.label}
                          onChange={(e) =>
                            change({
                              ...row,
                              options: replaceAt(options, i, {
                                ...option,
                                label: e.target.value,
                              }),
                            })
                          }
                        />
                        <RowActions
                          rows={options}
                          index={i}
                          onChange={(options) => change({ ...row, options })}
                        />
                      </div>
                    ))}
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        change({
                          ...row,
                          options: [
                            ...options,
                            { key: crypto.randomUUID(), label: "" },
                          ],
                        })
                      }
                    >
                      <Plus />
                      {t("addOption")}
                    </Button>
                  </>
                )}
              </div>
            )}
            {row.type === "table" && (
              <div className="mt-3 border-s-2 ps-3">
                <Fields
                  nested
                  rows={row.children}
                  onChange={(items) =>
                    change({
                      ...row,
                      children: items.filter((item) => item.type !== "table"),
                    })
                  }
                />
              </div>
            )}
          </div>
        );
      })}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => add("text")}
        >
          <Plus />
          {t(nested ? "addColumn" : "addField")}
        </Button>
        {!nested && (
          <Button
            type="button"
            variant="secondary"
            size="sm"
            aria-expanded={show}
            onClick={() => setShow(!show)}
          >
            <LayoutGrid />
            {t("library")}
          </Button>
        )}
      </div>
      {!nested && show && (
        <div className="grid gap-4 rounded-xl border bg-muted/25 p-4 sm:grid-cols-2">
          {groups.map((group) => (
            <div key={group.name}>
              <p className="mb-2 text-xs font-medium text-muted-foreground">
                {t(group.name)}
              </p>
              <div className="grid grid-cols-3 gap-1.5 sm:grid-cols-4">
                {group.types.map((type) => {
                  const Icon = icons[type];
                  return (
                    <Button
                      type="button"
                      key={type}
                      variant="outline"
                      className="h-auto min-h-14 whitespace-normal flex-col gap-1 px-1 py-2 text-xs"
                      onClick={() => add(type)}
                    >
                      <Icon className="text-muted-foreground" />
                      {t(`fields.${type}`)}
                    </Button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
