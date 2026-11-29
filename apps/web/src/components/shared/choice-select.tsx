import { Fragment, type ComponentProps, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

type ChoiceOption = { value: string; label: ReactNode; disabled?: boolean };

type ChoiceTriggerProps = Pick<
  ComponentProps<typeof SelectTrigger>,
  | "id"
  | "className"
  | "size"
  | "autoFocus"
  | "onBlur"
  | "ref"
  | "aria-label"
  | "aria-describedby"
  | "aria-invalid"
  | "aria-labelledby"
>;

type ChoiceProps = ChoiceTriggerProps & {
  options: readonly ChoiceOption[];
  name?: string;
  required?: boolean;
  disabled?: boolean;
  placeholder?: ReactNode;
};

function ChoiceItems({ options }: Pick<ChoiceProps, "options">) {
  return (
    <SelectContent alignItemWithTrigger={false}>
      {options.map(({ value, label, disabled }) => (
        <SelectItem key={value} value={value} disabled={disabled}>
          {label}
        </SelectItem>
      ))}
    </SelectContent>
  );
}

export function ChoiceSelect({
  value,
  defaultValue,
  onChange,
  options,
  name,
  required,
  disabled,
  placeholder,
  ...trigger
}: ChoiceProps & {
  value?: string | null;
  defaultValue?: string;
  onChange?: (value: string) => void;
}) {
  const { t } = useTranslation("runtime");
  return (
    <Select
      items={options}
      name={name}
      value={value}
      defaultValue={
        value === undefined
          ? (
              options.find((option) => option.value === defaultValue) ??
              options.find((option) => !option.disabled)
            )?.value
          : undefined
      }
      required={required}
      disabled={disabled}
      onValueChange={(next) => {
        if (next !== null) onChange?.(next);
      }}
    >
      <SelectTrigger {...trigger}>
        <SelectValue>
          {(selected: string | null) =>
            options.find((option) => option.value === selected)?.label ??
            placeholder ??
            t("choose")
          }
        </SelectValue>
      </SelectTrigger>
      <ChoiceItems options={options} />
    </Select>
  );
}

export function MultiChoiceSelect({
  value,
  onChange,
  options,
  name,
  required,
  disabled,
  placeholder,
  ...trigger
}: ChoiceProps & {
  value: readonly string[];
  onChange: (value: string[]) => void;
}) {
  const { t } = useTranslation("runtime");
  return (
    <Select
      multiple
      items={options}
      name={name}
      value={value}
      required={required}
      disabled={disabled}
      onValueChange={onChange}
    >
      <SelectTrigger {...trigger}>
        <SelectValue>
          {() => {
            const selected = value.flatMap((id) => {
              const option = options.find((item) => item.value === id);
              return option ? [option] : [];
            });
            return selected.length
              ? selected.map(({ value: id, label }, index) => (
                  <Fragment key={id}>
                    {index > 0 && ", "}
                    {label}
                  </Fragment>
                ))
              : (placeholder ?? t("choose"));
          }}
        </SelectValue>
      </SelectTrigger>
      <ChoiceItems options={options} />
    </Select>
  );
}
