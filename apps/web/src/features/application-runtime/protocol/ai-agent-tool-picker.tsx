import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { X } from "lucide-react";
import type {
  AiConfigReadInput,
  AiConfigReadOutput,
} from "@/api/generated/capability-ai-config";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { useAiKey } from "@/features/ai/shared";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { capabilityLabel } from "@/lib/capability";

const limit = 24;
const scopes = {
  none: "toolsNone",
  selected: "toolsSelected",
  all: "toolsAll",
} as const;
export type ToolScope = keyof typeof scopes;

type Option = NonNullable<AiConfigReadOutput["agentToolOptions"]>[number];
const toolRef = (item: Option) => `${item.name}@${item.version}`;

function useToolOptions(
  filter: NonNullable<AiConfigReadInput["toolSearch"]>,
  enabled: boolean,
) {
  const session = useSession();
  const key = useAiKey(
    "agent-tools",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  return useQuery({
    queryKey: [...key, filter],
    enabled,
    queryFn: async ({ signal }) =>
      (
        (await runtimeRead(
          "ai.config.read",
          { toolSearch: filter },
          signal,
        )) as AiConfigReadOutput
      ).agentToolOptions ?? [],
  });
}

export function AgentToolScope({
  mode,
  selected,
  onModeChange,
  onChange,
  readOnly = false,
}: {
  mode: ToolScope;
  selected: string[];
  onModeChange?: (mode: ToolScope) => void;
  onChange?: (selected: string[]) => void;
  readOnly?: boolean;
}) {
  const { t } = useTranslation("governance");
  const tr = (key: string) => t(`aiSettings.agents.${key}`);
  const id = useId();
  return (
    <fieldset className="grid min-w-0 gap-2">
      <legend className="text-sm font-medium">{tr("tools")}</legend>
      {readOnly ? (
        <p className="text-sm">{tr(scopes[mode])}</p>
      ) : (
        <RadioGroup
          className="flex flex-wrap gap-4"
          aria-label={tr("tools")}
          value={mode}
          onValueChange={(value) =>
            onModeChange?.(
              value === "selected" || value === "all" ? value : "none",
            )
          }
        >
          {(Object.keys(scopes) as ToolScope[]).map((scope) => (
            <div key={scope} className="flex items-center gap-2">
              <RadioGroupItem id={`${id}-${scope}`} value={scope} />
              <Label htmlFor={`${id}-${scope}`}>{tr(scopes[scope])}</Label>
            </div>
          ))}
        </RadioGroup>
      )}
      {mode === "all" && (
        <p className="text-sm text-muted-foreground">{tr("toolsAllHint")}</p>
      )}
      {mode === "selected" && (
        <AgentToolPicker
          selected={selected}
          readOnly={readOnly}
          onChange={onChange}
        />
      )}
    </fieldset>
  );
}

function AgentToolPicker({
  selected,
  readOnly,
  onChange,
}: {
  selected: string[];
  readOnly: boolean;
  onChange?: (selected: string[]) => void;
}) {
  const { t, i18n } = useTranslation("governance");
  const tr = (key: string) => t(`aiSettings.agents.${key}`);
  const id = useId();
  const [keyword, setKeyword] = useState("");
  const matches = useToolOptions({ keyword: keyword.trim() }, !readOnly);
  const saved = useToolOptions({ refs: selected }, selected.length > 0);
  const choices = matches.data ?? [];
  const byRef = new Map(
    [...(saved.data ?? []), ...choices].map((item) => [toolRef(item), item]),
  );
  const title = (item: Option) => capabilityLabel(i18n, item.name, item.title);
  const toggle = (ref: string, enabled: boolean) => {
    if (!enabled) onChange?.(selected.filter((item) => item !== ref));
    else if (selected.length < limit && !selected.includes(ref)) {
      onChange?.([...selected, ref]);
    }
  };

  return (
    <div className="grid gap-2">
      {selected.length > 0 && (
        <ul className="flex flex-wrap gap-2">
          {selected.map((ref, index) => {
            const option = byRef.get(ref);
            const label = option
              ? `${title(option)} · ${option.version}`
              : t("aiSettings.agents.savedTool", { number: index + 1 });
            return (
              <li
                key={ref}
                className="flex items-center gap-1 rounded-md border px-2 text-sm"
              >
                <span className="py-1">{label}</span>
                {!readOnly && (
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label={t("aiSettings.agents.removeTool", {
                      name: label,
                    })}
                    onClick={() => toggle(ref, false)}
                  >
                    <X aria-hidden />
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {!readOnly && (
        <>
          <Label htmlFor={id}>{tr("searchTools")}</Label>
          <Input
            id={id}
            type="search"
            placeholder={tr("searchTools")}
            maxLength={120}
            value={keyword}
            aria-describedby={`${id}-limit`}
            onChange={(event) => setKeyword(event.target.value)}
          />
          <p id={`${id}-limit`} className="text-sm text-muted-foreground">
            {t("aiSettings.agents.selectionLimit", {
              count: selected.length,
              limit,
            })}
          </p>
          {choices.length > 0 ? (
            <ul className="grid max-h-48 gap-1 overflow-y-auto rounded-md border p-2">
              {choices.map((item, index) => {
                const ref = toolRef(item);
                const checked = selected.includes(ref);
                const checkboxId = `${id}-tool-${index}`;
                return (
                  <li
                    key={ref}
                    className="flex items-center gap-2 rounded-sm p-1.5"
                  >
                    <Checkbox
                      id={checkboxId}
                      checked={checked}
                      disabled={!checked && selected.length >= limit}
                      onCheckedChange={(value) => toggle(ref, value === true)}
                    />
                    <Label htmlFor={checkboxId} className="grid gap-1">
                      <span>{title(item)}</span>
                      <span className="break-all text-xs font-normal text-muted-foreground">
                        {ref}
                      </span>
                    </Label>
                  </li>
                );
              })}
            </ul>
          ) : (
            <p role="status" className="text-sm text-muted-foreground">
              {tr(
                matches.isError
                  ? "lookupError"
                  : matches.isFetching
                    ? "lookupLoading"
                    : "noToolsFound",
              )}
            </p>
          )}
          {matches.isError && (
            <div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void matches.refetch()}
              >
                {tr("retryLookup")}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  );
}
