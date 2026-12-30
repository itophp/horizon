import { useState, type ComponentProps } from "react";
import type { ChoiceSelect } from "@/components/shared/choice-select";

// null is an explicitly empty controlled value. Only uncontrolled fields
// inherit the Runtime selector's default option.
export function useChoice({
  options,
  value,
  defaultValue,
  onChange,
}: Pick<
  ComponentProps<typeof ChoiceSelect>,
  "options" | "value" | "defaultValue" | "onChange"
>) {
  const [local, setLocal] = useState(
    () =>
      (
        options.find((option) => option.value === defaultValue) ??
        options.find((option) => !option.disabled)
      )?.value,
  );
  const current = value === undefined ? local : value;
  function select(next: string) {
    if (current === next) return;
    if (value === undefined) setLocal(next);
    onChange?.(next);
  }
  return { current, select };
}
