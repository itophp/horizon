import { type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Eye, Pencil, SlidersHorizontal, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { ChoiceSelect } from "@/components/shared/choice-select";

export function Toggle({
  label,
  checked,
  onChange,
  disabled,
  name,
}: {
  label: string;
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
  name?: string;
}) {
  return (
    <label className="cr-opt-label">
      <Checkbox
        checked={checked}
        onCheckedChange={onChange}
        disabled={disabled}
        aria-label={name ?? label}
      />
      <span>{label}</span>
    </label>
  );
}

type NumberField = {
  label: string;
  value: number;
  onChange: (value: number) => void;
  disabled?: boolean;
  options: readonly (readonly [number, string, string?])[];
};
export function NumberSelect({
  label,
  value,
  options,
  onChange,
  disabled,
}: NumberField) {
  return (
    <ChoiceSelect
      aria-label={label}
      value={String(value)}
      disabled={disabled}
      options={options.map(([id, text]) => ({
        value: String(id),
        label: text,
      }))}
      onChange={(next) => onChange(Number(next))}
      className="cr-opt-select"
    />
  );
}
export function Radios({
  label,
  value,
  options,
  onChange,
  disabled,
}: NumberField) {
  return (
    <RadioGroup
      className="cr-opt-radios"
      aria-label={label}
      value={value}
      onValueChange={(next) => onChange(Number(next))}
      disabled={disabled}
    >
      {options.map(([id, text, hint]) => (
        <div className="cr-inline" key={id}>
          <label className="cr-opt-label">
            <RadioGroupItem value={id} aria-label={text} />
            {text}
          </label>
          {hint && <span className="cr-opt-hint">{hint}</span>}
        </div>
      ))}
    </RadioGroup>
  );
}

export function SettingsButton({
  title,
  readOnly,
  onClick,
}: {
  title: string;
  readOnly: boolean;
  onClick: () => void;
}) {
  const { t } = useTranslation("attendanceOptions");
  const Icon = readOnly ? Eye : SlidersHorizontal;
  return (
    <Button
      type="button"
      variant="outline"
      className="cr-btn"
      onClick={onClick}
      aria-label={t(readOnly ? "viewLabel" : "settingsLabel", { title })}
    >
      <Icon aria-hidden />
      {t(readOnly ? "view" : "settings")}
    </Button>
  );
}

export function OptionEntry({
  title,
  info,
  onEdit,
  onRemove,
  readOnly,
}: {
  title: string;
  info: ReactNode;
  onEdit: () => void;
  onRemove: () => void;
  readOnly: boolean;
}) {
  const { t } = useTranslation("attendanceOptions");
  return (
    <div className="cr-inline cr-opt-entry">
      <span>{title}</span>
      <span className="cr-opt-hint">{info}</span>
      {!readOnly && (
        <>
          <Button
            type="button"
            variant="link"
            className="cr-link"
            aria-label={t("editLabel", { title })}
            onClick={onEdit}
          >
            <Pencil aria-hidden />
            {t("edit")}
          </Button>
          <Button
            type="button"
            variant="link"
            className="cr-link"
            aria-label={t("removeLabel", { title })}
            onClick={onRemove}
          >
            <Trash2 aria-hidden />
            {t("remove")}
          </Button>
        </>
      )}
    </div>
  );
}
