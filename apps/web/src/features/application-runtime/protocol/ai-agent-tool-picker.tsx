import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { RefreshCw, X } from "lucide-react";
import type {
  AiConfigReadInput,
  AiConfigReadOutput,
} from "@/api/generated/capability-ai-config";
import type { PermissionDefinition } from "@/api/generated/models";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { useAiKey } from "@/features/ai/shared";
import { useSession } from "@/features/identity/auth";
import {
  PermissionTable,
  type GrantChange,
} from "@/features/identity/permission-table";
import {
  buildPermissionTree,
  permissionApplicationLabel,
  permissionModuleLabel,
} from "@/features/identity/permission-tree";
import { runtimeRead } from "@/lib/capabilities";
import { capabilityLabel } from "@/lib/capability";

const scopes = {
  none: "toolsNone",
  selected: "toolsSelected",
  all: "toolsAll",
} as const;
export type ToolScope = keyof typeof scopes;
type Option = NonNullable<AiConfigReadOutput["agentToolOptions"]>[number];
export const toolRef = (option: Option) => option.name + "@" + option.version;

async function readOptions(
  toolSearch: NonNullable<AiConfigReadInput["toolSearch"]>,
  signal: AbortSignal,
) {
  return (await runtimeRead(
    "ai.config.read",
    { toolSearch },
    signal,
  )) as AiConfigReadOutput;
}

// Both the capability picker and the team write controls use the same
// permission-scoped catalog, including the server's read/write classification.
export function useAgentToolCatalog(enabled: boolean) {
  const session = useSession();
  const key = useAiKey(
    "agent-tools",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  const catalog = useQuery({
    queryKey: [...key, "catalog"],
    queryFn: ({ signal }) => readOptions({}, signal),
    enabled,
  });
  return { key, catalog };
}

function toolDefinition(option: Option): PermissionDefinition {
  return {
    application: option.application,
    applicationLabelKey: option.applicationLabelKey,
    module: option.module,
    action: "",
    code: toolRef(option),
    title: option.title,
    description: toolRef(option),
    scopeConfigurable: false,
    temporaryEligible: false,
  };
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
  const tr = (key: string) => t("aiSettings.agents." + key);
  const id = useId();
  const limitId = id + "-limit";
  const [keyword, setKeyword] = useState("");
  const { key, catalog } = useAgentToolCatalog(!readOnly);
  const choices = catalog.data?.agentToolOptions ?? [];
  const limit = catalog.data?.agentToolLimit;
  const availableRefs = new Set(choices.map(toolRef));
  const pinned = selected.filter((ref) => !availableRefs.has(ref));
  const saved = useQuery({
    queryKey: [...key, "saved", pinned],
    queryFn: ({ signal }) => readOptions({ refs: pinned }, signal),
    enabled: pinned.length > 0 && (readOnly || !catalog.isPending),
  });

  const options = [...choices, ...(saved.data?.agentToolOptions ?? [])].map(
    toolDefinition,
  );
  const selection = new Set(selected);
  const labelOf = (definition: PermissionDefinition) =>
    capabilityLabel(i18n, definition.code.split("@")[0], definition.title);
  const language = i18n.resolvedLanguage ?? i18n.language;
  const search = keyword.trim().toLocaleLowerCase(language);
  const visible = options.filter((definition) =>
    [
      labelOf(definition),
      definition.code,
      permissionApplicationLabel(
        definition.application,
        definition.applicationLabelKey,
        t,
      ),
      permissionModuleLabel(definition.application, definition.module, t),
    ].some((value) => value.toLocaleLowerCase(language).includes(search)),
  );
  const applications = buildPermissionTree(
    visible,
    (definition) => selection.has(definition.code),
    t,
    language,
    labelOf,
  );

  function updatedSelection(changes: GrantChange[]) {
    const next = new Set(selected);
    for (const { definition, effect } of changes) {
      if (effect === "allow") next.add(definition.code);
      else next.delete(definition.code);
    }
    return [...next];
  }

  const canChange = (changes: GrantChange[]) => {
    const count = updatedSelection(changes).length;
    return count <= selected.length || (limit !== undefined && count <= limit);
  };

  const lookupError = (!readOnly && catalog.isError) || saved.isError;
  const loading = (!readOnly && catalog.isFetching) || saved.isFetching;
  const resolved = new Set(options.map((definition) => definition.code));
  const unavailable = selected.filter((ref) => !resolved.has(ref));

  return (
    <div className="grid min-w-0 gap-2">
      {!readOnly && (
        <>
          <Label htmlFor={id}>{tr("searchTools")}</Label>
          <Input
            id={id}
            type="search"
            placeholder={tr("searchTools")}
            maxLength={120}
            value={keyword}
            aria-describedby={limit === undefined ? undefined : limitId}
            onChange={(event) => setKeyword(event.target.value)}
          />
          {limit !== undefined && (
            <p id={limitId} className="text-sm text-muted-foreground">
              {t("aiSettings.agents.selectionLimit", {
                count: selected.length,
                limit,
              })}
            </p>
          )}
        </>
      )}
      {lookupError && (
        <div className="flex flex-wrap items-center gap-2">
          <p role="status" className="text-sm text-muted-foreground">
            {tr("lookupError")}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              if (!readOnly && catalog.isError) void catalog.refetch();
              if (saved.isError) void saved.refetch();
            }}
          >
            <RefreshCw aria-hidden />
            {tr("retryLookup")}
          </Button>
        </div>
      )}
      {loading && (
        <p role="status" className="text-sm text-muted-foreground">
          {tr("lookupLoading")}
        </p>
      )}
      {applications.length > 0 && (
        <div className="permission-matrix max-h-80 overflow-auto">
          <PermissionTable
            applications={applications}
            hintId={readOnly || limit === undefined ? undefined : limitId}
            editor={{
              account: false,
              disabled: readOnly,
              labelOf,
              effectOf: (definition) =>
                selection.has(definition.code) ? "allow" : "inherit",
              canChange,
              setGrants: (changes) => {
                if (canChange(changes)) onChange?.(updatedSelection(changes));
              },
            }}
          />
        </div>
      )}
      {!loading && !lookupError && applications.length === 0 && (
        <p role="status" className="text-sm text-muted-foreground">
          {tr("noToolsFound")}
        </p>
      )}
      {!loading && unavailable.length > 0 && (
        <ul className="flex flex-wrap gap-2">
          {unavailable.map((ref) => {
            const label = t("aiSettings.agents.savedTool", {
              number: selected.indexOf(ref) + 1,
            });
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
                    onClick={() =>
                      onChange?.(selected.filter((item) => item !== ref))
                    }
                  >
                    <X aria-hidden />
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
