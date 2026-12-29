import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import {
  developmentStatus,
  type DevelopmentStatus,
  type Story,
  type Flow,
} from "../model";
import { useStudio } from "./i18n";

export function StatusPicker({
  label,
  value,
  onChange,
}: {
  label: string;
  value?: DevelopmentStatus;
  onChange?: (value?: DevelopmentStatus) => void;
}) {
  const t = useStudio();
  if (!onChange) return <small>{t(value ?? "unsetStatus")}</small>;
  return (
    <NativeSelect
      size="sm"
      className="oa-development"
      aria-label={label}
      title={label}
      value={value ?? ""}
      onChange={(e) =>
        onChange(
          e.target.value ? developmentStatus.parse(e.target.value) : undefined,
        )
      }
    >
      <NativeSelectOption value="">{t("unsetStatus")}</NativeSelectOption>
      {developmentStatus.options.map((key) => (
        <NativeSelectOption key={key} value={key}>
          {t(key)}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  );
}

export function DevelopmentField<T extends Story | Flow>({
  record,
  readOnly,
  onCommit,
}: {
  record: T;
  readOnly: boolean;
  onCommit: (record: T) => void;
}) {
  const t = useStudio();
  return (
    <StatusPicker
      label={t("statusFor", { name: record.name })}
      value={record.developmentStatus}
      onChange={
        readOnly
          ? undefined
          : (value) => {
              const next = { ...record };
              if (value) next.developmentStatus = value;
              else delete next.developmentStatus;
              onCommit(next);
            }
      }
    />
  );
}
