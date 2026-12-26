import { ApiError } from "@/api/client/request";
import { errorText } from "@/features/identity/shared";
import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import type { AiConfigReadOutput } from "@/api/generated/capability-ai-config";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Loading } from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import { useAiKey } from "@/features/ai/shared";
import { runtimeRead } from "@/lib/capabilities";
import { SaveForm } from "./ai-model-settings-controls";
import type { ComponentRendererProps } from "./component-registry";

export function AIAgentBindings({
  data,
  props,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const workspace = data as AiConfigReadOutput | undefined;
  if (!workspace) return <Loading />;
  return (
    <BindingEditor
      key={workspace.revision}
      workspace={workspace}
      canBind={!readOnly && props.canBind === true}
      emit={emit}
    />
  );
}

function BindingEditor({
  workspace,
  canBind,
  emit,
}: {
  workspace: AiConfigReadOutput;
  canBind: boolean;
  emit: ComponentRendererProps["emit"];
}) {
  const { t } = useTranslation("governance");
  const tr = (key: string) => t(`aiSettings.agents.${key}`);
  const id = useId();
  const [slot, setSlot] = useState("");
  const [selected, setSelected] = useState("");
  const [error, setError] = useState<string | ApiError>();
  const options = [...(workspace.agents ?? [])]
    .sort(
      (a, b) =>
        (a.name || a.id).localeCompare(b.name || b.id) ||
        a.id.localeCompare(b.id) ||
        b.version - a.version,
    )
    .map((agent) => ({
      id: `${agent.id}@${agent.version}`,
      label: t("aiSettings.agents.namedVersion", {
        name: agent.name || agent.id,
        version: agent.version,
      }),
    }));
  const bindings = workspace.agentBindings ?? [];

  function changeSlot(value: string) {
    setSlot(value);
    setSelected(
      bindings.find((binding) => binding.slot === value.trim())?.ref ?? "",
    );
    setError(undefined);
  }

  async function save() {
    setError(undefined);
    const current = bindings.find((binding) => binding.slot === slot.trim());
    if ((!current && !selected) || current?.ref === selected) {
      setError("bindingUnchanged");
      return false;
    }
    const result = await emit(
      "bind",
      {
        baseRevision: workspace.revision,
        slot: slot.trim(),
        ref: selected,
      },
      {
        onError: (code, cause) =>
          setError(
            code === "conflict" && !cause?.issue
              ? "conflict"
              : (cause ?? new ApiError(code, 400)),
          ),
      },
    );
    if (result !== true) setError((previous) => previous ?? "error");
    return result === true;
  }

  return (
    <Card render={<section />}>
      <CardHeader>
        <h2 className="text-base font-semibold">{tr("bindings")}</h2>
      </CardHeader>
      <CardContent className="grid gap-4">
        {bindings.length === 0 ? (
          <p className="text-sm text-muted-foreground">{tr("unbound")}</p>
        ) : (
          <ul className="grid gap-2 divide-y rounded-md border">
            {bindings.map((binding) => (
              <li
                key={binding.slot}
                className="flex flex-wrap items-center gap-3 px-3 py-2 text-sm"
              >
                <code className="grow break-all">{binding.slot}</code>
                <span>
                  {options.find((option) => option.id === binding.ref)?.label ??
                    tr("unavailableAgent")}
                </span>
                {canBind && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => changeSlot(binding.slot)}
                  >
                    {tr("editBinding")}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        {canBind && (
          <SaveForm
            disabled={false}
            submitLabel={tr("saveBinding")}
            submit={save}
          >
            <div className="grid gap-2">
              <Label htmlFor={id}>{tr("slot")}</Label>
              <Input
                id={id}
                value={slot}
                onChange={(event) => changeSlot(event.target.value)}
                required
                list={id + "-scenes"}
                maxLength={160}
                aria-describedby={`${id}-hint`}
              />
              <datalist id={id + "-scenes"}>
                {[
                  "component:table-column",
                  "component:detail-analysis",
                  "component:form-assistant",
                  "component:batch-import",
                  "component:mail-analysis",
                ].map((slot) => (
                  <option key={slot} value={slot} />
                ))}
              </datalist>
              <p id={`${id}-hint`} className="text-sm text-muted-foreground">
                {tr("slotHint")}
              </p>
            </div>
            <AgentVersionPicker
              value={selected}
              onChange={setSelected}
              knownLabel={
                options.find((option) => option.id === selected)?.label
              }
            />
            {error && (
              <Alert variant="destructive">
                {error instanceof ApiError ? errorText(error, t) : tr(error)}
              </Alert>
            )}
          </SaveForm>
        )}
      </CardContent>
    </Card>
  );
}

type AgentOption = NonNullable<AiConfigReadOutput["agentOptions"]>[number];

export function AgentVersionPicker({
  value,
  onChange,
  knownLabel,
  label,
  allowed,
}: {
  value: string;
  onChange: (ref: string) => void;
  knownLabel?: string;
  label?: string;
  allowed?: ReadonlySet<string>;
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
  const items = (options.data ?? [])
    .filter(({ ref }) => !allowed || allowed.has(ref))
    .map(({ ref, name, version }: AgentOption) => ({
      ref,
      label: t("aiSettings.agents.namedVersion", { name, version }),
    }));
  const selected =
    items.find((item) => item.ref === value) ??
    (value
      ? {
          ref: value,
          label: knownLabel ?? t("aiSettings.agents.unavailableAgent"),
        }
      : null);
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label ?? t("aiSettings.agents.version")}</Label>
      <Combobox
        items={items}
        value={selected}
        itemToStringLabel={(item) => item.label}
        isItemEqualToValue={(item, current) => item.ref === current.ref}
        filter={null}
        onOpenChange={setOpen}
        onInputValueChange={setKeyword}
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
      {value && (
        <div>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => onChange("")}
          >
            {t("aiSettings.agents.clear")}
          </Button>
        </div>
      )}
    </div>
  );
}
