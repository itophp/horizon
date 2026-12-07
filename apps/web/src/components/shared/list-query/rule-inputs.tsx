import { useTranslation } from "react-i18next";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Input } from "@/components/ui/input";
import { conditionLabels, typedValue, type ListFilter } from "./model";

export function RuleInputs({
  field,
  rule,
  onChange,
}: {
  field: RuntimeListFilterField;
  rule: ListFilter;
  onChange: (rule: ListFilter) => void;
}) {
  const { t } = useTranslation("runtime");
  const label = t(field.labelKey);
  const options =
    field.valueType === "boolean"
      ? [
          { value: "true", label: t("filters.yes") },
          { value: "false", label: t("filters.no") },
        ]
      : field.options?.map((opt) => ({
          value: opt.value,
          label: t(opt.labelKey),
        }));
  return (
    <>
      <ChoiceSelect
        className="w-full min-w-0"
        value={rule.condition}
        aria-label={t("filters.condition", { field: label })}
        onChange={(condition) => onChange({ ...rule, condition })}
        options={field.conditions.map((value) => ({
          value,
          label: t(conditionLabels[value]),
        }))}
      />
      {options ? (
        <ChoiceSelect
          className="w-full min-w-0"
          value={String(rule.value)}
          options={options}
          placeholder={t("choose")}
          aria-label={t("filters.value", { field: label })}
          onChange={(text) =>
            onChange({ ...rule, value: typedValue(field, text) })
          }
        />
      ) : (
        <Input
          className="min-w-0"
          aria-label={t("filters.value", { field: label })}
          placeholder={t("filters.enterValue")}
          value={String(rule.value)}
          type={
            field.valueType === "date" || field.valueType === "number"
              ? field.valueType
              : "text"
          }
          step={field.valueType === "number" ? "any" : undefined}
          onChange={(e) => onChange({ ...rule, value: e.target.value })}
        />
      )}
    </>
  );
}
