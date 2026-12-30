import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
export function StoryFilter({
  label,
  all,
  empty,
  options,
  value,
  onChange,
}: {
  label: string;
  all: string;
  empty: string;
  options: ReadonlyMap<string, string>;
  value?: string;
  onChange: (value?: string) => void;
}) {
  // A prefix distinguishes a blank field from "all" without reserving a role name or module ID.
  return (
    <NativeSelect
      size="sm"
      aria-label={label}
      title={
        value === undefined ? all : value === "" ? empty : options.get(value)
      }
      value={value === undefined ? "" : `:${value}`}
      onChange={(e) =>
        onChange(e.target.value ? e.target.value.slice(1) : undefined)
      }
    >
      <NativeSelectOption value="">{all}</NativeSelectOption>
      <NativeSelectOption value=":">{empty}</NativeSelectOption>
      {Array.from(options, ([id, name]) => (
        <NativeSelectOption key={id} value={`:${id}`}>
          {name}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  );
}
