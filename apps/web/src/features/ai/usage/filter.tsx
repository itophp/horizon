import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import type {
  AiUsageOptionsInput,
  AiUsageOptionsOutput,
} from "@/api/generated/capability-ai-config";
import { useAiKey } from "../shared";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { Label } from "@/components/ui/label";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";

export function UsageFilter({
  field,
  label,
  base,
  value,
  onChange,
}: {
  field: NonNullable<AiUsageOptionsInput["field"]>;
  label: string;
  base: Pick<AiUsageOptionsInput, "from" | "to" | "scope" | "zone" | "agent">;
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation("ai");
  const id = useId();
  const session = useSession();
  const scope = useAiKey(
    "usage-options",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  const [keyword, setKeyword] = useState("");
  const [open, setOpen] = useState(false);
  const input = {
    ...base,
    agent: field === "agent" ? undefined : base.agent,
    field,
    selected: value || undefined,
    keyword: keyword.slice(0, 120),
  };
  const options = useQuery({
    queryKey: [...scope, input],
    enabled:
      (open || !!value) && session.permissions.includes("ai.usage.options"),
    queryFn: async ({ signal }) =>
      (
        (await runtimeRead(
          "ai.usage.options",
          input,
          signal,
        )) as AiUsageOptionsOutput
      ).items,
  });
  type Option = AiUsageOptionsOutput["items"][number];
  const choices = (options.data ?? []).map((item) =>
    field === "origin"
      ? {
          ...item,
          label: t(`usage.origins.${item.value}`, { defaultValue: item.label }),
        }
      : item,
  );
  const selected =
    choices.find((item) => item.value === value) ??
    (value
      ? {
          value,
          label: ["organization", "department", "account"].includes(field)
            ? t("usage.selected")
            : value,
        }
      : null);
  return (
    <div className="grid min-w-0 gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Combobox<Option>
        items={choices}
        value={selected}
        itemToStringLabel={(item) => item.label}
        isItemEqualToValue={(item, selected) => item.value === selected.value}
        filter={null}
        onOpenChange={setOpen}
        onInputValueChange={setKeyword}
        onValueChange={(next) => {
          onChange(next?.value ?? "");
          setKeyword("");
        }}
      >
        <ComboboxInput id={id} showClear placeholder={t("usage.all")} />
        <ComboboxContent>
          <ComboboxEmpty>
            {t(
              options.isFetching
                ? "usage.loading"
                : options.isError
                  ? "usage.loadError"
                  : "usage.noOptions",
            )}
          </ComboboxEmpty>
          <ComboboxList>
            {(item: Option) => (
              <ComboboxItem key={item.value} value={item}>
                {item.label}
              </ComboboxItem>
            )}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
    </div>
  );
}
