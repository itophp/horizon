import { useId, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { X, RefreshCw } from "lucide-react";
import type { AiConfigReadOutput } from "@/api/generated/capability-ai-config";
import { Button } from "@/components/ui/button";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";

import { Label } from "@/components/ui/label";

import { useSession } from "@/features/identity/auth";
import { useAiKey } from "@/features/ai/shared";
import { runtimeRead } from "@/lib/capabilities";

type AgentOption = NonNullable<AiConfigReadOutput["agentOptions"]>[number];

export function AgentVersionPicker({
  value,
  onChange,
  knownLabel,
  label,
  allowed,
  excluded,
}: {
  value: string;
  onChange: (ref: string) => void;
  knownLabel?: string;
  label?: string;
  allowed?: ReadonlySet<string>;
  excluded?: ReadonlySet<string>;
}) {
  const { t } = useTranslation("governance");
  const id = useId();
  const [keyword, setKeyword] = useState("");
  const [open, setOpen] = useState(false);
  const session = useSession();
  const key = useAiKey(
    "agent-version-options",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  const input = {
    agentSearch: {
      keyword: keyword.slice(0, 120),
      selected: value || undefined,
    },
  };
  const options = useQuery({
    queryKey: [...key, input],
    enabled: open || !!value,
    queryFn: async ({ signal }) =>
      (
        (await runtimeRead(
          "ai.config.read",
          input,
          signal,
        )) as AiConfigReadOutput
      ).agentOptions ?? [],
  });
  const items = useMemo(
    () =>
      (options.data ?? [])
        .filter(
          (item) =>
            (!allowed || allowed.has(item.ref)) && !excluded?.has(item.ref),
        )
        .map(({ ref, name, version }: AgentOption) => ({
          ref,
          label: t("aiSettings.agents.namedVersion", {
            name:
              name && name !== ref.split("@")[0]
                ? name
                : t("aiSettings.agents.unnamed"),
            version,
          }),
        })),
    [options.data, allowed, excluded, t],
  );
  const selected = useMemo(
    () =>
      items.find((item) => item.ref === value) ??
      (value
        ? {
            ref: value,
            label: knownLabel ?? t("aiSettings.agents.unavailableAgent"),
          }
        : null),
    [items, value, knownLabel, t],
  );
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label ?? t("aiSettings.agents.version")}</Label>
      <Combobox
        items={items}
        value={selected}
        itemToStringLabel={(item) => item.label}
        isItemEqualToValue={(item, current) => item.ref === current.ref}
        filter={null}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) setKeyword("");
        }}
        onInputValueChange={(text, details) => {
          if (
            details.reason === "input-change" ||
            details.reason === "input-clear"
          )
            setKeyword(text);
        }}
        onValueChange={(item) => {
          onChange(item?.ref ?? "");
          setKeyword("");
        }}
      >
        <ComboboxInput
          id={id}
          showClear
          placeholder={t("aiSettings.agents.searchAgents")}
        />
        <ComboboxContent>
          <ComboboxEmpty>
            {t(
              options.isError
                ? "aiSettings.agents.lookupError"
                : options.isFetching
                  ? "aiSettings.agents.lookupLoading"
                  : "aiSettings.agents.noAgentsFound",
            )}
          </ComboboxEmpty>
          <ComboboxList>
            {(item: { ref: string; label: string }) => (
              <ComboboxItem key={item.ref} value={item}>
                {item.label}
              </ComboboxItem>
            )}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
      {options.isError && (
        <Button
          type="button"
          variant="outline"
          onClick={() => void options.refetch()}
        >
          <RefreshCw aria-hidden />
          {t("aiSettings.agents.retryLookup")}
        </Button>
      )}
      {value && (
        <div>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => onChange("")}
          >
            <X aria-hidden />
            {t("aiSettings.agents.clear")}
          </Button>
        </div>
      )}
    </div>
  );
}
