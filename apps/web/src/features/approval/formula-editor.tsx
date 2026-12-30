import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { Field } from "./design";

export function FormulaEditor({
  field,
  fields,
  onChange,
}: {
  field: Field;
  fields: Field[];
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation("approval");
  const input = useRef<HTMLInputElement>(null);
  const expression = field.expression ?? "";
  const variables = fields.filter(
    (item) =>
      item.key !== field.key &&
      ["number", "money", "formula"].includes(item.type),
  );
  const labels = new Map(
    variables.map((item) => [item.key, item.label || t("fieldName")]),
  );
  function insert(key: string) {
    const editor = input.current;
    if (!editor) return;
    const start = editor.selectionStart ?? expression.length;
    editor.setRangeText(`[${key}]`, start, editor.selectionEnd ?? start, "end");
    onChange(editor.value);
    editor.focus();
  }
  return (
    <div className="grid min-w-0 gap-2">
      <p className="text-xs text-muted-foreground">
        {t("control.formulaHelp")}
      </p>
      {!!variables.length && (
        <div className="flex flex-wrap gap-1">
          {variables.map(({ key }) => (
            <Button
              key={key}
              type="button"
              variant="outline"
              size="sm"
              className="max-w-full"
              onClick={() => insert(key)}
            >
              <Plus />
              <span className="truncate">{labels.get(key)}</span>
            </Button>
          ))}
        </div>
      )}
      <Input
        ref={input}
        aria-label={t("expression")}
        placeholder={t("expression")}
        value={expression}
        onChange={(event) => onChange(event.target.value)}
      />
      {expression && (
        <p className="text-sm wrap-anywhere">
          {expression.replace(
            /\[([^\]]+)\]/g,
            (_, key: string) => labels.get(key) ?? t("control.missingVariable"),
          )}
        </p>
      )}
    </div>
  );
}
