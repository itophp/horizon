import type { ComponentProps } from "react";
import { useChoice } from "./use-choice";
import type { ChoiceSelect as RuntimeChoice } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

// For a short set of mutually exclusive options inside an existing sheet.
export function SegmentedChoice({
  options,
  name,
  disabled,
  defaultValue,
  value,
  onChange,
}: ComponentProps<typeof RuntimeChoice>) {
  const { current, select } = useChoice({
    options,
    value,
    defaultValue,
    onChange,
  });
  return (
    <span className="mobile-segments" role="group">
      {options.map((option) => (
        <Button
          type="button"
          variant="ghost"
          disabled={disabled || option.disabled}
          key={option.value}
          aria-label={
            typeof option.label === "string" ? option.label : undefined
          }
          aria-pressed={current === option.value}
          onClick={() => select(option.value)}
        >
          {option.label}
        </Button>
      ))}
      {name && (
        <Input
          type="hidden"
          name={name}
          value={current ?? ""}
          disabled={disabled}
        />
      )}
    </span>
  );
}

export { SegmentedChoice as ChoiceSelect };
