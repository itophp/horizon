import { useState } from "react";
import { useTranslation } from "react-i18next";
import { RotateCcw, X } from "lucide-react";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { QuickSearch } from "./quick-search";
import {
  applyListQuery,
  conditionLabels,
  initialRule,
  typedValue,
} from "./model";
import { FieldFilter } from "./field-filter";
import { FilterDialog } from "./filter-dialog";
import type { ListQueryModel } from "./model";

function QuickChoice({
  state,
  field,
  onResult,
}: {
  state: ListQueryModel;
  field: RuntimeListFilterField;
  onResult: (ok: boolean) => void;
}) {
  const { t } = useTranslation("runtime");
  const rules = state.filters.filter((f) => f.key === field.key);
  const name = t(field.labelKey);
  const custom =
    rules.length > 1 || (rules.length === 1 && rules[0].condition !== "eq");
  const options =
    field.valueType === "boolean"
      ? [
          { value: "true", label: t("filters.yes") },
          { value: "false", label: t("filters.no") },
        ]
      : (field.options ?? []).map((opt) => ({
          value: opt.value,
          label: t(opt.labelKey),
        }));
  return (
    <ChoiceSelect
      size="sm"
      className="max-w-full shrink-0"
      aria-label={t("filters.by", { field: name })}
      value={
        custom ? "custom" : rules.length ? "v:" + String(rules[0].value) : "all"
      }
      options={[
        { value: "all", label: t("filters.allField", { field: name }) },
        ...(custom
          ? [
              {
                value: "custom",
                label: t("filters.customField", { field: name }),
                disabled: true,
              },
            ]
          : []),
        ...options.map((o) => ({ ...o, value: "v:" + o.value })),
      ]}
      onChange={(value) => {
        const others = state.filters.filter((r) => r.key !== field.key);
        const next =
          value === "all"
            ? others
            : [
                ...others,
                {
                  key: field.key,
                  condition: "eq",
                  value: typedValue(field, value.slice(2)),
                },
              ];
        onResult(applyListQuery(state, next));
      }}
    />
  );
}

export function ListQueryBar({
  state,
  readOnly,
}: {
  state: ListQueryModel;
  readOnly: boolean;
}) {
  const { t } = useTranslation("runtime");
  const [error, setError] = useState(false);
  const visible = state.fields.filter((f) => f.defaultVisible);
  const search = visible.find((field) => field.valueType === "string");
  const defaults = state.fields
    .filter((f) => f.defaultValue !== undefined)
    .map(initialRule);
  const canReset =
    defaults.length > 0 &&
    (state.invalid ||
      defaults.length !== state.filters.length ||
      defaults.some(
        (rule) =>
          !state.filters.some(
            (f) =>
              f.key === rule.key &&
              f.condition === rule.condition &&
              f.value === rule.value,
          ),
      ));
  const quick = visible.filter((field) => field.valueType !== "string");
  if (
    !state.fields.length ||
    (readOnly && !state.filters.length && !state.invalid)
  )
    return null;
  const chips = state.filters.map((filter, index) => {
    const field = state.fields.find((item) => item.key === filter.key)!;
    const option = field.options?.find((item) => item.value === filter.value);
    const label = t("filters.applied", {
      field: t(field.labelKey),
      condition: t(conditionLabels[filter.condition]),
      value: option
        ? t(option.labelKey)
        : typeof filter.value === "boolean"
          ? t(filter.value ? "filters.yes" : "filters.no")
          : String(filter.value),
    });
    return (
      <span
        key={index}
        className="inline-flex h-6 max-w-full items-center gap-1 rounded-full border border-border bg-muted/40 ps-2.5 pe-1.5 text-xs text-foreground"
      >
        <span className="truncate" title={label}>
          {label}
        </span>
        {!readOnly && (
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            className="-me-1 rounded-full text-muted-foreground hover:text-foreground"
            aria-label={t("filters.remove", { filter: label })}
            onClick={() =>
              applyListQuery(
                state,
                state.filters.filter((_, i) => i !== index),
              )
            }
          >
            <X />
          </Button>
        )}
      </span>
    );
  });
  return (
    <div
      role="group"
      aria-label={t("filters.label")}
      className="flex min-w-0 flex-auto flex-wrap items-center gap-x-3 gap-y-2"
    >
      {!readOnly && (
        <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
          <div className="flex min-w-0 max-w-full items-center gap-1.5">
            {search && (
              <QuickSearch
                state={state}
                primary={search}
                onResult={(ok) => setError(!ok)}
              />
            )}
            <FilterDialog state={state} />
          </div>
          {quick.map((field) =>
            (field.valueType === "enum" || field.valueType === "boolean") &&
            field.defaultCondition === "eq" ? (
              <QuickChoice
                key={field.key}
                state={state}
                field={field}
                onResult={(ok) => setError(!ok)}
              />
            ) : (
              <FieldFilter key={field.key} state={state} field={field} />
            ),
          )}
        </div>
      )}
      {(chips.length > 0 || state.invalid || (!readOnly && canReset)) && (
        <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1.5">
          {chips}
          {!readOnly && (chips.length > 1 || state.invalid) && (
            <Button
              variant="ghost"
              size="xs"
              onClick={() => {
                setError(!applyListQuery(state, []));
              }}
            >
              <X />
              {t("filters.clear")}
            </Button>
          )}
          {!readOnly && canReset && (
            <Button
              variant="ghost"
              size="xs"
              onClick={() => {
                setError(!applyListQuery(state, defaults));
              }}
            >
              <RotateCcw />
              {t("filters.restore")}
            </Button>
          )}
        </div>
      )}
      {(error || state.invalid) && (
        <p role="alert" className="text-xs text-destructive">
          {t("filters.invalid")}
        </p>
      )}
    </div>
  );
}
