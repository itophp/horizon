import type { ComponentProps } from "react";
import {
  Controller,
  type Control,
  type FieldPath,
  type FieldValues,
} from "react-hook-form";
import { ChoiceSelect } from "./choice-select";

export function FormChoiceSelect<Values extends FieldValues>({
  control,
  name,
  asNumber,
  ...props
}: Omit<
  ComponentProps<typeof ChoiceSelect>,
  "name" | "value" | "defaultValue" | "onChange" | "onBlur" | "ref"
> & {
  control: Control<Values>;
  name: FieldPath<Values>;
  asNumber?: boolean;
}) {
  return (
    <Controller
      control={control}
      name={name}
      render={({ field }) => (
        <ChoiceSelect
          {...field}
          {...props}
          value={field.value == null ? null : String(field.value)}
          onChange={(value) => field.onChange(asNumber ? Number(value) : value)}
        />
      )}
    />
  );
}
