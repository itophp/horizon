import { useTranslation } from "react-i18next";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import type { Design, Field } from "./design";

const eligible = new Set<Field["type"]>([
  "text",
  "textarea",
  "number",
  "money",
  "date",
  "datetime",
  "single",
  "multi",
  "duration",
  "vacation",
  "business_trip",
  "out",
  "overtime",
]);

// The editor may replace fields individually or apply a suggested design.
// A replacement control must be selected explicitly, even if it reused a key.
export function retainedSummaryFields(design: Design, fields: Field[]) {
  if (!design.summaryFields?.length) return design.summaryFields;
  const types = new Map(design.fields.map(({ key, type }) => [key, type]));
  const kept = new Set(
    fields
      .filter(({ key, type }) => eligible.has(type) && types.get(key) === type)
      .map(({ key }) => key),
  );
  return design.summaryFields.filter((key) => kept.has(key));
}

export function SummaryFields({
  fields,
  selected = [],
  disabled,
  onChange,
}: {
  fields: Field[];
  selected?: string[];
  disabled: boolean;
  onChange: (keys: string[]) => void;
}) {
  const { t } = useTranslation("approval");
  const choices = fields.filter((field) => eligible.has(field.type));
  return (
    <fieldset className="min-w-0 border-t pt-3">
      <legend className="float-start w-full text-sm font-medium">
        {t("summaryFields.title")}
      </legend>
      <p className="clear-both pt-1 text-xs text-muted-foreground">
        {t(choices.length ? "summaryFields.hint" : "summaryFields.empty")}
      </p>
      {choices.length > 0 && (
        <div className="mt-3 flex flex-wrap gap-x-6 gap-y-3">
          {choices.map(({ key, type, label }, index) => (
            <Label key={key} className="min-w-0">
              <Checkbox
                checked={selected.includes(key)}
                disabled={disabled}
                onCheckedChange={(checked) =>
                  onChange(
                    checked
                      ? [...selected, key]
                      : selected.filter((id) => id !== key),
                  )
                }
              />
              <span className="min-w-0 wrap-anywhere">
                {label.trim() ||
                  t("summaryFields.untitled", {
                    index: index + 1,
                    type: t(`fields.${type}`),
                  })}
              </span>
            </Label>
          ))}
        </div>
      )}
    </fieldset>
  );
}
