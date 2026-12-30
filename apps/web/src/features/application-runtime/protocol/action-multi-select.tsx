import { useTranslation } from "react-i18next";
import {
  Combobox,
  ComboboxChip,
  ComboboxChips,
  ComboboxChipsInput,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxItem,
  ComboboxList,
  useComboboxAnchor,
} from "@/components/ui/combobox";
import type { ActionField } from "./action-form";

export function ActionMultiSelect({
  id,
  field,
  value,
  disabled,
  invalid,
  describedBy,
  onChange,
}: {
  id: string;
  field: ActionField;
  value: string[];
  disabled?: boolean;
  invalid?: boolean;
  describedBy?: string;
  onChange: (values: string[]) => void;
}) {
  const { t } = useTranslation();
  const anchor = useComboboxAnchor();
  const options = new Map(
    (field.options ?? []).map((option) => [
      String(option.value),
      {
        label: option.labelKey
          ? t(option.labelKey)
          : (option.label ?? String(option.value)),
        disabled: option.disabled,
      },
    ]),
  );
  const label = (item: string) =>
    options.get(item)?.label ?? t("runtime:components.noOptions");
  return (
    <Combobox
      multiple
      disabled={disabled}
      items={[...options.keys()]}
      value={value}
      onValueChange={onChange}
      itemToStringLabel={label}
    >
      <ComboboxChips ref={anchor}>
        {value.map((item) => (
          <ComboboxChip
            key={item}
            className="h-auto max-w-full whitespace-normal"
          >
            <span className="wrap-anywhere">{label(item)}</span>
          </ComboboxChip>
        ))}
        <ComboboxChipsInput
          id={id}
          aria-required={field.required}
          aria-invalid={invalid}
          aria-describedby={describedBy}
        />
      </ComboboxChips>
      <ComboboxContent anchor={anchor}>
        <ComboboxEmpty>{t("runtime:components.noOptions")}</ComboboxEmpty>
        <ComboboxList>
          {(item: string) => (
            <ComboboxItem
              key={item}
              value={item}
              disabled={options.get(item)?.disabled}
            >
              <span className="wrap-anywhere">{label(item)}</span>
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxContent>
    </Combobox>
  );
}
