import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import type { UseFormReturn } from "react-hook-form";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Label } from "@/components/ui/label";
import { ListSearch } from "@/features/identity/shared";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";
import { capabilityLabel } from "@/lib/capability";
import { useEmployeeText } from "./labels";
import type { Post, Source } from "./workspace-api";
import { Parameters, setConstraints } from "./parameters";

export type SourceProps = {
  state: Post;
  tools: Source[];
  form: UseFormReturn<Post>;
};

function useToolLabel() {
  const { i18n } = useTranslation();
  const label = useEmployeeText();
  return (tool: Source) => {
    const [name, version] = tool.ref.split("@");
    return label("version", {
      name: capabilityLabel(i18n, name, tool.title),
      version,
    });
  };
}

export function SourceFields({ state, tools, form }: SourceProps) {
  const id = useId();
  const label = useEmployeeText();
  const toolLabel = useToolLabel();
  const choices = tools.filter((tool) => tool.readOnly);
  const selected = choices.find((tool) => tool.ref === state.source);
  const {
    setValue,
    formState: { errors },
  } = form;
  function change(next: Source | null) {
    const ref = next?.ref ?? "";
    if (ref === state.source) return;
    const keep = state.allow.filter((item) => item !== state.source);
    setValue("allow", ref ? [...new Set([...keep, ref])] : keep);
    setValue("events", []);
    const fixed = state.constraints?.[ref];
    if (fixed) {
      setValue("parameters", fixed);
      setConstraints(form, state, ref);
    } else form.unregister("parameters");
    setValue("source", ref, { shouldValidate: true });
  }
  return (
    <>
      <div className="grid gap-2">
        <Label htmlFor={id}>{label("source")}</Label>
        <Combobox
          items={choices}
          value={selected ?? null}
          itemToStringLabel={toolLabel}
          isItemEqualToValue={(a, b) => a.ref === b.ref}
          onValueChange={change}
        >
          <ComboboxInput
            id={id}
            placeholder={label("sourceSearch")}
            aria-invalid={!!errors.source}
          />
          <ComboboxContent>
            <ComboboxEmpty>{label("nothingFound")}</ComboboxEmpty>
            <ComboboxList>
              {(item: Source) => (
                <ComboboxItem
                  key={item.ref}
                  value={item}
                  disabled={state.deny.includes(item.ref)}
                >
                  {toolLabel(item)}{" "}
                  {state.deny.includes(item.ref) && label("blocked")}
                </ComboboxItem>
              )}
            </ComboboxList>
          </ComboboxContent>
        </Combobox>
        <p className="text-sm text-muted-foreground">{label("sourceHint")}</p>
        {choices.length === 0 ? (
          <p role="status">{label("noSources")}</p>
        ) : state.source && !selected ? (
          <p role="alert" className="text-destructive">
            {label("missingSource")}
          </p>
        ) : (
          errors.source && (
            <p role="alert" className="text-destructive">
              {label("sourceRequired")}
            </p>
          )
        )}
      </div>
      {selected && (
        <Parameters
          key={selected.ref}
          source={selected}
          form={form}
          state={state}
        />
      )}
    </>
  );
}

export function ToolPermissions({ state, tools, form }: SourceProps) {
  const label = useEmployeeText();
  const toolLabel = useToolLabel();
  const [search, setSearch] = useState("");
  const filtered = tools.filter((tool) =>
    [tool.ref, toolLabel(tool)].some((value) =>
      value.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()),
    ),
  );
  function update(ref: string, mode: string) {
    for (const field of ["allow", "deny"] as const) {
      const keep = state[field].filter((item) => item !== ref);
      form.setValue(field, mode === field ? [...keep, ref] : keep, {
        shouldDirty: true,
      });
    }
    if (mode !== "allow" && state.constraints?.[ref])
      setConstraints(form, state, ref);
  }
  return (
    <fieldset className="grid min-w-0 gap-2">
      <legend className="text-sm font-medium">{label("permissions")}</legend>
      <p className="text-sm text-muted-foreground">{label("permissionHint")}</p>
      <ListSearch value={search} onChange={setSearch} />
      <div className="grid max-h-80 divide-y overflow-y-auto rounded-md border px-3">
        {filtered.length === 0 && (
          <p className="py-3 text-sm text-muted-foreground">
            {label("nothingFound")}
          </p>
        )}
        {filtered.map((tool) => {
          const name = toolLabel(tool);
          const mode = state.deny.includes(tool.ref)
            ? "deny"
            : state.allow.includes(tool.ref)
              ? "allow"
              : "none";
          return (
            <div
              key={tool.ref}
              className="flex flex-wrap items-center justify-between gap-2 py-2"
            >
              <div className="min-w-0 flex-1 text-sm wrap-anywhere">
                <span>{name}</span>
                <p className="text-xs text-muted-foreground">
                  {label(tool.readOnly ? "readAction" : "writeAction")}
                </p>
                {state.constraints?.[tool.ref] && (
                  <p className="text-xs text-muted-foreground">
                    {label("constrained", {
                      fields: Object.keys(state.constraints[tool.ref]).join(
                        ", ",
                      ),
                    })}
                  </p>
                )}
              </div>
              <ChoiceSelect
                aria-label={name}
                value={mode}
                onChange={(next) => update(tool.ref, next)}
                disabled={tool.ref === state.source}
                options={["none", "allow", "deny"].map((value) => ({
                  value,
                  label: label(value),
                }))}
              />
              {mode === "allow" && tool.ref !== state.source && (
                <div className="w-full">
                  <Parameters source={tool} form={form} state={state} />
                </div>
              )}
            </div>
          );
        })}
      </div>
    </fieldset>
  );
}

export function SourceSummary({
  state,
  tools,
}: Pick<SourceProps, "state" | "tools">) {
  const label = useEmployeeText();
  const toolLabel = useToolLabel();
  const name = (ref: string) => {
    const tool = tools.find((item) => item.ref === ref);
    return tool ? toolLabel(tool) : label("missingSource");
  };
  return (
    <>
      {state.source && <p>{name(state.source)}</p>}
      {state.events.length > 0 && (
        <p className="wrap-anywhere">{state.events.join(", ")}</p>
      )}
      {(["allow", "deny"] as const).map((key) => (
        <div key={key} className="grid grid-cols-[8rem_minmax(0,1fr)] gap-2">
          <span className="text-muted-foreground">{label(key)}</span>
          <p className="wrap-anywhere">
            {state[key].length
              ? state[key].map(name).join(", ")
              : label("emptySelection")}
          </p>
        </div>
      ))}
    </>
  );
}
