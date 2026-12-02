import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { Check, ListFilter as FilterIcon, X } from "lucide-react";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  isConfiguredFilter,
  validateListFilters,
  type ListFilter,
  type ListFilterState,
} from "./list-filter-state";

const conditionLabels: Record<string, string> = {
  eq: "filters.conditions.eq",
  ne: "filters.conditions.ne",
  gt: "filters.conditions.gt",
  gte: "filters.conditions.gte",
  lt: "filters.conditions.lt",
  lte: "filters.conditions.lte",
  contains: "filters.conditions.contains",
  notContains: "filters.conditions.notContains",
};

export function ListFilters({
  state,
  readOnly,
}: {
  state: ListFilterState;
  readOnly: boolean;
}) {
  const { t } = useTranslation("runtime");
  const [, setParams] = useSearchParams();
  const [more, setMore] = useState(false);
  const extraId = useId();
  const visible = state.fields.filter((field) => field.defaultVisible);
  const extra = state.fields.filter((field) => !field.defaultVisible);

  function apply(filters: ListFilter[]) {
    try {
      validateListFilters(state.inputSchema, filters);
    } catch {
      return false;
    }
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      for (const field of state.fields) {
        if (field.legacyQuery) next.delete(field.legacyQuery);
      }
      next.set(state.param, JSON.stringify(filters));
      for (const param of state.resetParams) next.delete(param);
      return next;
    });
    return true;
  }

  function renderField(field: RuntimeListFilterField) {
    return (
      <FilterEditor
        key={field.key}
        field={field}
        onApply={(filter) => apply([...state.filters, filter])}
      />
    );
  }

  return (
    <div
      className="flex flex-col gap-2"
      role="group"
      aria-label={t("filters.label")}
    >
      {!readOnly && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            {visible.map(renderField)}
            {extra.length > 0 && (
              <Button
                variant="ghost"
                size="sm"
                aria-expanded={more}
                aria-controls={extraId}
                onClick={() => setMore(!more)}
              >
                <FilterIcon />
                {t("filters.more")}
              </Button>
            )}
          </div>
          {extra.length > 0 && (
            <div
              id={extraId}
              hidden={!more}
              className={more ? "flex flex-wrap items-center gap-2" : undefined}
            >
              {more && extra.map(renderField)}
            </div>
          )}
        </>
      )}
      {(state.filters.length > 0 || state.invalid) && (
        <div className="flex flex-wrap items-center gap-2">
          {state.filters.map((filter, index) => {
            const field = state.fields.find(({ key }) => key === filter.key);
            if (!field) return null;
            const option = field.options?.find(
              ({ value }) => value === filter.value,
            );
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
                className="inline-flex max-w-full items-center gap-1 rounded-md border px-2 text-sm"
                key={`${filter.key}:${filter.condition}:${index}`}
              >
                <span className="truncate" title={label}>
                  {label}
                </span>
                {!readOnly && (
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t("filters.remove", { filter: label })}
                    onClick={() =>
                      apply(state.filters.filter((_, item) => item !== index))
                    }
                  >
                    <X />
                  </Button>
                )}
              </span>
            );
          })}
          {!readOnly && (
            <Button variant="ghost" size="sm" onClick={() => apply([])}>
              <X />
              {t("filters.clear")}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

function FilterEditor({
  field,
  onApply,
}: {
  field: RuntimeListFilterField;
  onApply: (filter: ListFilter) => boolean;
}) {
  const { t } = useTranslation("runtime");
  const [open, setOpen] = useState(false);
  const [condition, setCondition] = useState(field.defaultCondition);
  const [text, setText] = useState("");
  const [error, setError] = useState(false);

  function begin(open: boolean) {
    if (open) {
      setCondition(field.defaultCondition);
      setText(
        field.defaultValue === undefined ? "" : String(field.defaultValue),
      );
      setError(false);
    }
    setOpen(open);
  }

  const label = t(field.labelKey);
  const valueLabel = t("filters.value", { field: label });
  const options =
    field.valueType === "boolean"
      ? [
          { value: "true", label: t("filters.yes") },
          { value: "false", label: t("filters.no") },
        ]
      : field.options?.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }));
  return (
    <Popover open={open} onOpenChange={begin}>
      <PopoverTrigger render={<Button variant="outline" size="sm" />}>
        <FilterIcon />
        {label}
      </PopoverTrigger>
      <PopoverContent align="start">
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            const value =
              field.valueType === "number" && text.trim() !== ""
                ? Number(text)
                : field.valueType === "boolean" && text !== ""
                  ? text === "true"
                  : field.valueType === "string"
                    ? text.trim()
                    : text;
            const filter = { key: field.key, condition, value };
            if (!isConfiguredFilter([field], filter) || !onApply(filter))
              setError(true);
            else setOpen(false);
          }}
        >
          <ChoiceSelect
            value={condition}
            aria-label={t("filters.condition", { field: label })}
            onChange={setCondition}
            options={field.conditions.map((value) => ({
              value,
              label: t(conditionLabels[value]),
            }))}
          />
          {options ? (
            <ChoiceSelect
              value={text}
              aria-label={valueLabel}
              placeholder={valueLabel}
              onChange={setText}
              options={options}
            />
          ) : (
            <Input
              aria-label={valueLabel}
              aria-invalid={error}
              value={text}
              type={
                field.valueType === "date" || field.valueType === "number"
                  ? field.valueType
                  : "text"
              }
              step={field.valueType === "number" ? "any" : undefined}
              onChange={(event) => setText(event.target.value)}
            />
          )}
          {error && (
            <p role="alert" className="text-destructive">
              {t("filters.invalid")}
            </p>
          )}
          <Button type="submit" size="sm" className="self-end">
            <Check />
            {t("filters.apply")}
          </Button>
        </form>
      </PopoverContent>
    </Popover>
  );
}
