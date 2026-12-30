import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import type { RequirementDocument } from "../model";
import { useStudio } from "./i18n";

export function StoryModulePicker({
  doc,
  value,
  label,
  onChange,
}: {
  doc: RequirementDocument;
  value?: string;
  label: string;
  onChange?: (id: string) => void;
}) {
  const t = useStudio();
  if (!onChange)
    return (
      <span className="oa-story-value">
        {doc.apps.find((a) => a.id === value)?.name ?? t("storyUnassigned")}
      </span>
    );
  return (
    <NativeSelect
      data-story-edit=""
      className="w-full"
      size="sm"
      aria-label={label}
      value={value ?? ""}
      onChange={(e) => onChange(e.target.value)}
    >
      <NativeSelectOption value="">{t("storyUnassigned")}</NativeSelectOption>
      {doc.apps.map((app) => (
        <NativeSelectOption key={app.id} value={app.id}>
          {app.name}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  );
}
