import { Plus, Trash2, Copy, ListFilter } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { ApprovalDatePicker } from "./date-picker";
import { Reference } from "./references";
import { replaceAt, type Field, type Rule, type Predicate } from "./design";

const compare = ["eq", "ne", "gt", "gte", "lt", "lte", "between"];
const operators: Record<string, string[]> = {
  number: compare,
  money: compare,
  date: compare,
  datetime: compare,
  text: ["eq", "ne", "contains", "excludes"],
  textarea: ["eq", "ne", "contains", "excludes"],
  single: ["eq", "ne", "in", "notIn"],
  multi: ["some", "every", "none", "exact"],
  file: [],
  table: [],
};
const blank = (): Predicate => ({ source: "field", field: "", op: "" });
const group = (): Rule["groups"][number] => ({
  match: "all",
  conditions: [blank()],
});
const directory = {
  applicant: "accounts",
  department: "departments",
  organization: "organizations",
} as const;

function operatorPath(field: Field | undefined, op: string) {
  return (field?.type === "date" || field?.type === "datetime") &&
    ["gt", "gte", "lt", "lte"].includes(op)
    ? `rule.dateOps.${op}`
    : `rule.ops.${op}`;
}

export function ConditionSummary({
  rule,
  fields,
}: {
  rule: Rule;
  fields: Field[];
}) {
  const { t } = useTranslation("approval");
  const join = (match: Rule["match"]) =>
    " " + t(match === "all" ? "rule.and" : "rule.or") + " ";
  function describe(p: Predicate) {
    const field = fields.find((f) => f.key === p.field);
    if (!p.op) return t("rule.completeRule");
    const operator = t(operatorPath(field, p.op));
    if (p.source !== "field")
      return [
        t(`rule.${p.source}`),
        operator,
        t("rule.selectionCount", { count: p.ids?.filter(Boolean).length ?? 0 }),
      ].join(" ");
    if (
      !field ||
      !(
        operators[field.type]?.includes(p.op) ||
        ["empty", "filled"].includes(p.op)
      )
    )
      return t("rule.stale");
    const pieces = [field.label || t("fieldName"), operator];
    if (!["empty", "filled"].includes(p.op)) {
      const values = p.values?.map((v) => {
        if (field.type === "datetime") return v.replace("T", " ");
        if (field.type === "multi" || field.type === "single")
          return (
            field.options?.find((o) => o.key === v)?.label ?? t("rule.stale")
          );
        return v;
      });
      pieces.push(values?.join(", ") || t("rule.completeRule"));
    }
    return pieces.join(" ");
  }
  return (
    <p className="text-xs leading-5 break-words text-muted-foreground">
      {rule.groups
        .map((g) => {
          const summary =
            g.conditions.map(describe).join(join(g.match)) ||
            t("rule.completeRule");
          return rule.groups.length > 1 && g.conditions.length > 1
            ? "(" + summary + ")"
            : summary;
        })
        .join(join(rule.match))}
    </p>
  );
}

function Criterion({
  item,
  fields,
  disabled,
  change,
  remove,
}: {
  item: Predicate;
  fields: Field[];
  disabled: boolean;
  change: (p: Predicate) => void;
  remove: () => void;
}) {
  const { t } = useTranslation("approval");
  const field = fields.find((f) => f.key === item.field);
  const ops =
    item.source === "field"
      ? field
        ? [...(operators[field.type] ?? []), "empty", "filled"]
        : []
      : ["in", "notIn"];
  const values = item.values ?? [];
  function setOperand(index: number, value?: string) {
    const next =
      item.op === "between" ? [values[0] ?? "", values[1] ?? ""] : [""];
    next[index] = value ?? "";
    change({ ...item, values: next });
  }
  const ids = item.ids ?? [];
  const sources = [
    ...Object.keys(directory).map((value) => ({
      value,
      label: t(`rule.${value}`),
    })),
    ...fields
      .filter((f) => operators[f.type])
      .map((f) => ({
        value: "field:" + f.key,
        label: f.label || t("fieldName"),
      })),
  ];
  const invalid =
    item.source === "field" &&
    !!item.field &&
    (!field ||
      !ops.includes(item.op) ||
      (["single", "multi"].includes(field.type) &&
        values.some((v) => !field.options?.some((o) => o.key === v))));
  return (
    <div className="min-w-0 space-y-2 rounded-lg border bg-background p-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <ChoiceSelect
          aria-label={t("rule.source")}
          className="min-w-24 max-w-full flex-1"
          disabled={disabled}
          placeholder={t("rule.source")}
          value={
            item.source === "field"
              ? field
                ? "field:" + field.key
                : null
              : item.source
          }
          options={sources}
          onChange={(v) => {
            if (v.startsWith("field:")) {
              const f = fields.find((f) => f.key === v.slice(6))!;
              change({
                source: "field",
                field: f.key,
                op: operators[f.type][0] ?? "filled",
              });
            } else
              change({ source: v as Predicate["source"], op: "in", ids: [] });
          }}
        />
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("rule.removeCondition")}
          disabled={disabled}
          onClick={remove}
        >
          <Trash2 />
        </Button>
      </div>
      {invalid && (
        <p role="alert" className="text-xs text-destructive">
          {t("rule.stale")}
        </p>
      )}
      {ops.length > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          <ChoiceSelect
            aria-label={t("rule.operator")}
            disabled={disabled}
            value={item.op || null}
            options={ops.map((value) => ({
              value,
              label: t(operatorPath(field, value)),
            }))}
            onChange={(op) => change({ ...item, op, values: undefined })}
          />
          {item.source !== "field" ? (
            <div className="flex min-w-0 flex-wrap gap-2">
              {ids.map((id, i) => (
                <div className="flex min-w-0 items-center" key={i}>
                  <Reference
                    source={directory[item.source as keyof typeof directory]}
                    label={t(`rule.${item.source}`)}
                    id={id}
                    disabled={disabled}
                    onChange={(newId) =>
                      change({ ...item, ids: replaceAt(ids, i, newId) })
                    }
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("remove")}
                    onClick={() =>
                      change({ ...item, ids: ids.filter((_, j) => i !== j) })
                    }
                  >
                    <Trash2 />
                  </Button>
                </div>
              ))}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => change({ ...item, ids: [...ids, 0] })}
              >
                <Plus />
                {t("rule.addReference")}
              </Button>
            </div>
          ) : (
            field &&
            item.op &&
            !["empty", "filled"].includes(item.op) &&
            (field.type === "multi" || field.type === "single" ? (
              <div className="flex flex-wrap gap-3">
                {field.options?.map((option) => (
                  <Label key={option.key}>
                    <Checkbox
                      checked={values.includes(option.key)}
                      onCheckedChange={(checked) =>
                        change({
                          ...item,
                          values: checked
                            ? ["eq", "ne"].includes(item.op)
                              ? [option.key]
                              : [...values, option.key]
                            : values.filter((k) => k !== option.key),
                        })
                      }
                    />
                    {option.label}
                  </Label>
                ))}
                {!field.options?.length && (
                  <span className="text-xs text-muted-foreground">
                    {t("rule.noOptions")}
                  </span>
                )}
              </div>
            ) : (
              Array.from({ length: item.op === "between" ? 2 : 1 }, (_, i) => {
                const label = t(i ? "rule.upper" : "rule.value");
                return field.type === "datetime" ? (
                  <fieldset
                    key={i}
                    className="min-w-40 flex-1"
                    disabled={disabled}
                  >
                    <ApprovalDatePicker
                      type="datetime"
                      label={label}
                      hint={label}
                      value={values[i]}
                      onChange={(value) => setOperand(i, value)}
                    />
                  </fieldset>
                ) : (
                  <Input
                    key={i}
                    className="min-w-28 flex-1"
                    aria-label={label}
                    placeholder={label}
                    type={field.type === "date" ? "date" : "text"}
                    inputMode={
                      ["money", "number"].includes(field.type)
                        ? "decimal"
                        : undefined
                    }
                    value={values[i] ?? ""}
                    onChange={(e) => setOperand(i, e.target.value)}
                  />
                );
              })
            ))
          )}
        </div>
      )}
    </div>
  );
}

export function Conditions({
  label,
  rule,
  fields,
  disabled,
  onChange,
}: {
  label: string;
  rule?: Rule;
  fields: Field[];
  disabled: boolean;
  onChange: (rule?: Rule) => void;
}) {
  const { t } = useTranslation("approval");
  function relation(
    match: Rule["match"],
    set: (v: Rule["match"]) => void,
    outer = false,
  ) {
    return (
      <ChoiceSelect
        aria-label={t(outer ? "rule.groupRelation" : "rule.relation")}
        value={match}
        disabled={disabled}
        options={["all", "any"].map((value) => ({
          value,
          label: t(`rule.${outer ? "groups" : "conditions"}.${value}`),
        }))}
        onChange={(s) => set(s as Rule["match"])}
      />
    );
  }
  return (
    <div className="min-w-0 space-y-3 rounded-lg bg-muted/40 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Label>
          <Checkbox
            disabled={disabled}
            checked={!!rule}
            onCheckedChange={(v) =>
              onChange(v ? { match: "any", groups: [group()] } : undefined)
            }
          />
          <ListFilter className="size-4" />
          {label}
        </Label>
        {rule &&
          relation(rule.match, (match) => onChange({ ...rule, match }), true)}
      </div>
      {rule && (
        <>
          <ConditionSummary rule={rule} fields={fields} />
          {rule.groups.map((g, i) => {
            const update = (conditions: Predicate[], match = g.match) =>
              onChange({
                ...rule,
                groups: replaceAt(rule.groups, i, { match, conditions }),
              });
            return (
              <div
                key={i}
                className="space-y-2 border-s-2 border-primary/40 ps-3"
              >
                {i > 0 && (
                  <p className="text-xs font-semibold text-primary">
                    {t(rule.match === "all" ? "rule.and" : "rule.or")}
                  </p>
                )}
                <div className="flex flex-wrap items-center gap-1">
                  <strong className="text-xs">
                    {t("rule.group", { index: i + 1 })}
                  </strong>
                  {relation(g.match, (m) => update(g.conditions, m))}
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("rule.copy")}
                    onClick={() =>
                      onChange({ ...rule, groups: [...rule.groups, g] })
                    }
                  >
                    <Copy />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("rule.removeGroup")}
                    disabled={disabled || rule.groups.length === 1}
                    onClick={() =>
                      onChange({
                        ...rule,
                        groups: rule.groups.filter((_, j) => i !== j),
                      })
                    }
                  >
                    <Trash2 />
                  </Button>
                </div>
                {g.conditions.map((item, j) => (
                  <Criterion
                    key={j}
                    item={item}
                    fields={fields}
                    disabled={disabled}
                    change={(next) => update(replaceAt(g.conditions, j, next))}
                    remove={() =>
                      update(
                        g.conditions.length === 1
                          ? [blank()]
                          : g.conditions.filter((_, k) => k !== j),
                      )
                    }
                  />
                ))}
                <Button
                  variant="ghost"
                  type="button"
                  size="sm"
                  onClick={() => update([...g.conditions, blank()])}
                >
                  <Plus />
                  {t("rule.add")}
                </Button>
              </div>
            );
          })}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() =>
              onChange({ ...rule, groups: [...rule.groups, group()] })
            }
          >
            <Plus />
            {t("rule.addGroup")}
          </Button>
        </>
      )}
    </div>
  );
}
