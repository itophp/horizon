import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Plus, Trash2, Paperclip } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApprovalDatePicker } from "./date-picker";
import { ExtendedInput, ExtendedValue, isExtended } from "./extended-fields";
import { replaceAt, type Field } from "./design";

export type Values = Record<string, unknown>;
export function rowsOf(value: unknown): Values[] {
  return Array.isArray(value)
    ? value.filter((v) => v && typeof v === "object")
    : [];
}

export function ReadValues({
  fields,
  values,
  inline = false,
  children,
}: {
  fields: Field[];
  values: Values;
  inline?: boolean;
  children?: ReactNode;
}) {
  const { t } = useTranslation("approval");
  return (
    <dl
      className={
        inline
          ? "grid grid-cols-[fit-content(32%)_minmax(0,1fr)] gap-x-6 gap-y-4 text-sm wrap-anywhere [&>div]:col-span-full [&>div]:grid [&>div]:grid-cols-subgrid [&>div>dt]:text-muted-foreground"
          : "divide-y text-sm"
      }
    >
      {children}
      {fields.map((f) => {
        const value = values[f.key];
        if (f.type !== "tips" && (value == null || value === "")) return null;
        return (
          <div key={f.key} className={inline ? undefined : "py-2"}>
            <dt className="text-muted-foreground">{f.label}</dt>
            <dd
              className={
                inline
                  ? "min-w-0 whitespace-pre-wrap"
                  : "break-words whitespace-pre-wrap"
              }
            >
              {f.type === "table" ? (
                rowsOf(value).map((row, i) => (
                  <div className="my-2 rounded-lg border p-3" key={i}>
                    <strong>{t("item", { index: i + 1 })}</strong>
                    <ReadValues
                      fields={f.children}
                      values={row}
                      inline={inline}
                    />
                  </div>
                ))
              ) : isExtended(f.type) ? (
                <ExtendedValue field={f} value={value} />
              ) : (f.type === "file" || f.type === "image") &&
                Array.isArray(value) ? (
                t("fileCount", { count: value.length })
              ) : f.type === "single" || f.type === "multi" ? (
                (Array.isArray(value) ? value : [value])
                  .map(
                    (key) =>
                      f.options?.find((o) => o.key === key)?.label ??
                      t("unavailableValue"),
                  )
                  .join(", ")
              ) : ["string", "number"].includes(typeof value) ? (
                String(value)
              ) : (
                t("unavailableValue")
              )}
            </dd>
          </div>
        );
      })}
    </dl>
  );
}

type Props = {
  fields: Field[];
  values: Values;
  computedValues?: Values;
  change: (next: Values) => void;
  simulation?: boolean;
  names: Record<number, string>;
  upload?: (file: File, fieldKey: string, done: (id: number) => void) => void;
  prefix?: string;
};
export function ApplicationFields({
  fields,
  values,
  computedValues,
  change,
  names,
  simulation,
  prefix = "",
  upload,
}: Props) {
  const { t } = useTranslation("approval");
  return (
    <div className="grid min-w-0 gap-4 sm:grid-cols-2">
      {fields.map((f) => {
        const value = values[f.key];
        const update = (v: unknown) => {
          const next = { ...values, [f.key]: v };
          if (v === "" || v === undefined || (Array.isArray(v) && !v.length))
            delete next[f.key];
          change(next);
        };
        const title = (
          <span className="text-sm font-medium">
            {f.label}
            {f.required && (
              <span className="ms-1 text-destructive" aria-hidden="true">
                {t("required")}
              </span>
            )}
            {f.required && f.requiredHint && (
              <span className="block text-xs text-muted-foreground">
                {f.requiredHint}
              </span>
            )}
          </span>
        );
        if (f.type === "table") {
          const rows = rowsOf(value);
          const computedRows = new Map(
            rowsOf(computedValues?.[f.key]).map((row) => [row.rowId, row]),
          );
          return (
            <section key={f.key} className="col-span-full space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                {title}
                <Button
                  variant="outline"
                  size="sm"
                  type="button"
                  onClick={() =>
                    update([...rows, { rowId: crypto.randomUUID() }])
                  }
                >
                  <Plus />
                  {t("addRow")}
                </Button>
              </div>
              {rows.map((row, i) => (
                <div
                  className="space-y-2 rounded-xl border bg-muted/20 p-4"
                  key={String(row.rowId)}
                >
                  <div className="flex items-center justify-between">
                    <span className="text-xs font-medium">
                      {t("item", { index: i + 1 })}
                    </span>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t("removeRow", { index: i + 1 })}
                      onClick={() => update(rows.filter((_, j) => i !== j))}
                    >
                      <Trash2 />
                    </Button>
                  </div>
                  <ApplicationFields
                    fields={f.children}
                    values={row}
                    computedValues={computedRows.get(row.rowId)}
                    change={(next) => update(replaceAt(rows, i, next))}
                    names={names}
                    simulation={simulation}
                    prefix={prefix + f.key + "."}
                    upload={upload}
                  />
                </div>
              ))}
            </section>
          );
        }
        if (f.type === "single")
          return (
            <div key={f.key} className="grid content-start gap-2">
              {title}
              <ChoiceSelect
                aria-label={f.label}
                value={typeof value === "string" ? value : null}
                placeholder={f.hint || t("rule.choose")}
                options={[
                  { value: "", label: t("rule.clear") },
                  ...(f.options ?? []).map((o) => ({
                    value: o.key,
                    label: o.label,
                  })),
                ]}
                onChange={update}
              />
            </div>
          );
        if (f.type === "multi") {
          const selected: unknown[] = Array.isArray(value) ? value : [];
          return (
            <fieldset className="space-y-2" key={f.key}>
              <legend>{title}</legend>
              <div className="flex flex-wrap gap-3">
                {f.options?.map((o) => (
                  <Label key={o.key}>
                    <Checkbox
                      checked={selected.includes(o.key)}
                      onCheckedChange={(v) =>
                        update(
                          v
                            ? [...selected, o.key]
                            : selected.filter((k) => k !== o.key),
                        )
                      }
                    />
                    {o.label}
                  </Label>
                ))}
              </div>
            </fieldset>
          );
        }
        if (f.type === "textarea")
          return (
            <Label className="grid gap-2" key={f.key}>
              {title}
              <Textarea
                aria-label={f.label}
                value={String(value ?? "")}
                placeholder={f.hint}
                onChange={(e) => update(e.target.value)}
              />
            </Label>
          );
        if (isExtended(f.type))
          return (
            <fieldset key={f.key} className="col-span-full min-w-0 space-y-2">
              <legend>{title}</legend>
              <ExtendedInput
                field={f}
                value={value}
                update={update}
                simulation={simulation}
              />
            </fieldset>
          );
        if (f.type === "file" || f.type === "image") {
          if (simulation)
            return (
              <Label key={f.key}>
                <Checkbox
                  checked={Array.isArray(value) && value.length > 0}
                  onCheckedChange={(v) => update(v ? [1] : undefined)}
                />
                {title} {t("rule.sampleFile")}
              </Label>
            );
          const ids: number[] = Array.isArray(value) ? value : [];
          return (
            <div key={f.key} className="col-span-full space-y-2">
              <Label className="grid gap-2">
                {title}
                <Input
                  type="file"
                  accept={f.type === "image" ? "image/*" : undefined}
                  aria-required={f.required}
                  aria-label={f.label}
                  disabled={!upload}
                  onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = "";
                    if (file)
                      upload?.(file, prefix + f.key, (id) =>
                        update([...ids, id]),
                      );
                  }}
                />
              </Label>
              {!upload && (
                <p className="text-xs text-muted-foreground">{t("noUpload")}</p>
              )}
              {ids.map((id, i) => (
                <div key={id} className="flex items-center gap-2 text-sm">
                  <Paperclip className="size-4" />
                  {names[id] ?? t("fileNumber", { index: i + 1 })}
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("remove")}
                    onClick={() => update(ids.filter((x) => x !== id))}
                  >
                    <Trash2 />
                  </Button>
                </div>
              ))}
            </div>
          );
        }
        if (f.type === "date" || f.type === "datetime")
          return (
            <div key={f.key} className="grid min-w-0 content-start gap-2">
              {title}
              <ApprovalDatePicker
                type={f.type}
                label={f.label}
                hint={f.hint}
                required={f.required}
                value={value}
                onChange={update}
              />
            </div>
          );
        if (f.type === "formula") {
          const result = computedValues?.[f.key];
          return (
            <Label className="grid min-w-0 content-start gap-2" key={f.key}>
              {title}
              <Input
                aria-label={f.label}
                readOnly
                value={typeof result === "string" ? result : ""}
                placeholder={t(
                  simulation
                    ? "control.simulateFormula"
                    : "control.computeFormula",
                )}
              />
            </Label>
          );
        }
        if (!["text", "number", "money", "phone"].includes(f.type))
          return (
            <p key={f.key} role="alert">
              {t("unsupported", { label: f.label })}
            </p>
          );
        return (
          <Label className="grid min-w-0 gap-2" key={f.key}>
            {title}
            <Input
              type={
                f.type === "number"
                  ? "number"
                  : f.type === "phone"
                    ? "tel"
                    : "text"
              }
              step={f.type === "number" ? "any" : undefined}
              inputMode={f.type === "money" ? "decimal" : undefined}
              placeholder={f.hint}
              aria-label={f.label}
              aria-required={f.required}
              value={
                typeof value === "number" || typeof value === "string"
                  ? value
                  : ""
              }
              onChange={(e) =>
                update(
                  f.type === "number" &&
                    /^-?\d+$/.test(e.target.value) &&
                    Number.isSafeInteger(e.target.valueAsNumber)
                    ? e.target.valueAsNumber
                    : e.target.value,
                )
              }
            />
          </Label>
        );
      })}
    </div>
  );
}
