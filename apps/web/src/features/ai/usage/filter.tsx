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
  const { t, i18n } = useTranslation("ai");
  const id = useId();
  const session = useSession();
  const scope = useAiKey(
    "usage-options",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
    i18n.resolvedLanguage ?? "",
  );
  const [keyword, setKeyword] = useState("");
  const [open, setOpen] = useState(false);
  const isAgent = field === "agent";
  const canReadOptions = session.permissions.includes("ai.usage.options");
  const active = canReadOptions && (open || !!value);
  const input = {
    ...base,
    agent: isAgent ? undefined : base.agent,
    field,
    selected: value || undefined,
    keyword: keyword.slice(0, 120),
  };
  const options = useQuery({
    queryKey: [...scope, input],
    enabled: active,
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
  const choices = ((canReadOptions && options.data) || []).flatMap((item) => {
    if (isAgent) {
      const label =
        item.agentNameStatus === "builtin"
          ? t("usage.agentNames.builtin")
          : item.label.trim();
      return label && label !== item.value ? [{ ...item, label }] : [];
    }
    if (field === "origin") {
      return [
        {
          ...item,
          label: t(`usage.origins.${item.value}`, { defaultValue: item.label }),
        },
      ];
    }
    return [item];
  });
  // Built-in labels are localized here. Keep selected options available for display.
  const search = keyword.trim().toLocaleLowerCase(i18n.resolvedLanguage);
  const visibleChoices =
    isAgent && search
      ? choices.filter((item) =>
          item.label.toLocaleLowerCase(i18n.resolvedLanguage).includes(search),
        )
      : choices;
  const loading = options.isFetching;
  const failed = options.isError;
  const missingLabel = () => {
    if (isAgent) {
      return t(
        loading
          ? "usage.loading"
          : failed
            ? "usage.agentNames.error"
            : "usage.agentNameUnavailable",
      );
    }
    return ["organization", "department", "account"].includes(field)
      ? t("usage.selected")
      : value;
  };
  const selected =
    choices.find((item) => item.value === value) ??
    (value ? { value, label: missingLabel() } : null);
  return (
    <div className="grid min-w-0 gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Combobox<Option>
        items={visibleChoices}
        value={selected}
        itemToStringLabel={(item) => item.label}
        isItemEqualToValue={(item, selected) => item.value === selected.value}
        filter={null}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) setKeyword("");
        }}
        onInputValueChange={(next, details) => {
          if (
            details.reason === "input-change" ||
            details.reason === "input-clear"
          ) {
            setKeyword(next);
          }
        }}
        onValueChange={(next) => {
          onChange(next?.value ?? "");
          setKeyword("");
        }}
      >
        <ComboboxInput id={id} showClear placeholder={t("usage.all")} />
        <ComboboxContent>
          <ComboboxEmpty>
            {t(
              loading
                ? "usage.loading"
                : failed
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
