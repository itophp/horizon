import { ChoiceSelect } from "@/components/shared/choice-select";
import { useId, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { RuntimeTabs, TabsContent } from "./runtime-tabs";
import { pathValue } from "../expression";
import type { ComponentRendererProps } from "./component-registry";

type Field = {
  key: string;
  labelKey: string;
  group: string;
  type: "text" | "integer" | "select" | "json" | "password";
  defaultValue?: string;
  clearable?: boolean;
  optionRows?: { source: string; valuePath: string; labelPath: string };
  min?: number;
  max?: number;
  options?: { value: string; labelKey?: string; label?: string }[];
};
type Group = { id: string; labelKey: string };
type Entry = {
  key: string;
  value: string;
  overridden: boolean;
  configured?: boolean;
};
type Edit = { operation: "set" | "reset" | "clear"; value: string };

function displayValue(value: string): string {
  try {
    const parsed: unknown = JSON.parse(value);
    if (["string", "number", "boolean"].includes(typeof parsed))
      return String(parsed);
  } catch {
    // Entries without a scalar value have no editable default.
  }
  return "";
}

export function ChangeListForm({
  props,
  data,
  readOnly,
  emit,
}: ComponentRendererProps) {
  const { t } = useTranslation();
  const formId = useId();
  const definitions = pathValue(data, "definitions");
  const registered = Array.isArray(definitions)
    ? new Set(definitions.map((definition) => pathValue(definition, "key")))
    : undefined;
  const fields = ((props.fields ?? []) as Field[]).filter(
    (field) => !registered || registered.has(field.key),
  );
  const groups = ((props.groups ?? []) as Group[]).filter((item) =>
    fields.some((field) => field.group === item.id),
  );
  const source =
    typeof props.entriesPath === "string"
      ? pathValue(data, props.entriesPath)
      : data;
  const entries = (Array.isArray(source) ? source : []) as Entry[];
  const [selectedGroup, selectGroup] = useState<string>();
  const group =
    groups.find((item) => item.id === selectedGroup)?.id ?? groups[0]?.id;
  const [edits, setEdits] = useState<Record<string, Edit>>({});
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState<{
    key: string;
    fieldKey?: string;
    constraint?: string;
    saved?: boolean;
  }>();
  const [reason, setReason] = useState("");
  const entryFor = (key: string) => entries.find((entry) => entry.key === key);
  const writable = !readOnly && props.disabled !== true;
  const disabled = !writable || pending;

  function fieldOptions(field: Field) {
    const rows =
      field.optionRows && pathValue(props.optionData, field.optionRows.source);
    const options = field.options ?? [];
    if (!Array.isArray(rows) || !field.optionRows) return options;
    const { valuePath, labelPath } = field.optionRows;
    return [
      ...options,
      ...rows.flatMap((row): NonNullable<Field["options"]> => {
        const value = pathValue(row, valuePath);
        const label = pathValue(row, labelPath);
        return (typeof value === "string" || typeof value === "number") &&
          typeof label === "string"
          ? [{ value: JSON.stringify(value), label }]
          : [];
      }),
    ];
  }

  function edit(key: string, value: Edit) {
    setNotice(undefined);
    setEdits((previous) => ({ ...previous, [key]: value }));
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled || !event.currentTarget.reportValidity()) return;
    const changes: {
      key: string;
      operation: Edit["operation"];
      value: string;
    }[] = [];
    for (const field of fields) {
      const change = edits[field.key];
      if (!change) continue;
      const original = entryFor(field.key);
      if (change.operation === "reset") {
        if (original?.overridden)
          changes.push({ key: field.key, operation: "reset", value: "" });
        continue;
      }
      if (change.operation === "clear") {
        changes.push({ key: field.key, operation: "clear", value: "" });
        continue;
      }
      if (field.type === "password" && !change.value) continue;
      let value: string;
      if (field.type === "json") {
        try {
          JSON.parse(change.value);
        } catch {
          setNotice({
            key: "admin:errors.issue.format",
            fieldKey: field.labelKey,
            constraint: "JSON",
          });
          return;
        }
        value = change.value;
      } else if (field.type === "select") {
        if (
          !fieldOptions(field).some((option) => option.value === change.value)
        )
          continue;
        value = change.value;
      } else {
        const scalar =
          field.type === "integer" ? Number(change.value) : change.value;
        if (typeof scalar === "number" && !Number.isSafeInteger(scalar)) {
          setNotice({
            key: "admin:errors.issue.safeInteger",
            fieldKey: field.labelKey,
          });
          return;
        }
        value = JSON.stringify(scalar);
      }
      if (!original?.overridden || original.value !== value)
        changes.push({ key: field.key, operation: "set", value });
    }
    if (props.reasonKey && reason.trim().length < 5) {
      setNotice({
        key: "admin:errors.issue.minLength",
        fieldKey: String(props.reasonKey),
        constraint: "5",
      });
      return;
    }
    if (!changes.length) {
      setNotice({ key: String(props.noChangesKey ?? "governance:noChanges") });
      return;
    }
    setPending(true);
    setNotice(undefined);
    try {
      if (
        (await emit(
          "submit",
          { changes, reason: reason.trim() },
          { ephemeral: true },
        )) === true
      ) {
        setEdits({});
        setReason("");
        setNotice({
          key: String(props.successKey ?? "runtime:saved"),
          saved: true,
        });
      }
    } finally {
      setPending(false);
    }
  }

  function renderFields(panelFields: Field[]) {
    return (
      <Card
        render={<section />}
        variant="flush"
        className="entity-card gov-fields"
      >
        {panelFields.map((field) => {
          const original = entryFor(field.key);
          const raw = original?.value ?? field.defaultValue ?? "";
          const initialValue =
            field.type === "password"
              ? ""
              : field.type === "select" || field.type === "json"
                ? raw
                : displayValue(raw);
          const current = edits[field.key] ?? {
            operation: original?.overridden ? "set" : "reset",
            value: initialValue,
          };
          const label = t(field.labelKey);
          const id = `${formId}-${field.key}`;
          const changeValue = (value: string) =>
            edit(field.key, { ...current, value });
          const fieldDisabled =
            disabled ||
            Boolean(
              field.optionRows &&
              !Array.isArray(
                pathValue(props.optionData, field.optionRows.source),
              ),
            );
          const locked = fieldDisabled || current.operation !== "set";
          return (
            <div className="gov-setting-row" key={field.key}>
              <div>
                <label htmlFor={id}>{label}</label>
                {field.type === "password" &&
                  typeof props.configuredKey === "string" && (
                    <small>
                      {t(
                        String(
                          original?.configured
                            ? props.configuredKey
                            : props.secretHintKey,
                        ),
                      )}
                    </small>
                  )}
                {field.type !== "password" &&
                  typeof props.effectiveKey === "string" && (
                    <small>
                      {t(String(props.effectiveKey))} {raw}
                    </small>
                  )}
              </div>
              <div className="gov-setting-controls">
                <ChoiceSelect
                  aria-label={t(String(props.operationLabelKey), {
                    field: label,
                  })}
                  value={current.operation}
                  disabled={fieldDisabled}
                  onChange={(nextValue) =>
                    edit(field.key, {
                      ...current,
                      operation:
                        nextValue === "set"
                          ? "set"
                          : nextValue === "clear"
                            ? "clear"
                            : "reset",
                    })
                  }
                  options={[
                    { value: "reset", label: t(String(props.resetLabelKey)) },
                    { value: "set", label: t(String(props.setLabelKey)) },
                    ...(field.clearable
                      ? [
                          {
                            value: "clear",
                            label: t(String(props.clearLabelKey)),
                          },
                        ]
                      : []),
                  ]}
                />
                {field.type === "select" ? (
                  <ChoiceSelect
                    id={id}
                    disabled={locked}
                    required
                    value={current.value}
                    onChange={(nextValue) => changeValue(nextValue)}
                    options={fieldOptions(field).map((option) => ({
                      value: String(option.value),
                      label: option.labelKey
                        ? t(option.labelKey)
                        : (option.label ?? option.value),
                    }))}
                  />
                ) : (
                  <Input
                    id={id}
                    disabled={locked}
                    type={
                      field.type === "integer"
                        ? "number"
                        : field.type === "password"
                          ? "password"
                          : "text"
                    }
                    autoComplete={
                      field.type === "password" ? "new-password" : undefined
                    }
                    min={field.min}
                    max={field.max}
                    required={field.type === "integer"}
                    value={current.value}
                    onChange={(event) => changeValue(event.target.value)}
                  />
                )}
              </div>
            </div>
          );
        })}
      </Card>
    );
  }

  return (
    <form className="gov-settings" onSubmit={(event) => void submit(event)}>
      {groups.length > 1 && group ? (
        <RuntimeTabs
          tabs={groups.map((item) => ({
            id: item.id,
            label: t(item.labelKey),
          }))}
          value={group}
          onValueChange={selectGroup}
          wrap
        >
          {groups.map((item) => (
            <TabsContent key={item.id} value={item.id} keepMounted>
              {renderFields(fields.filter((field) => field.group === item.id))}
            </TabsContent>
          ))}
        </RuntimeTabs>
      ) : (
        renderFields(
          group ? fields.filter((field) => field.group === group) : fields,
        )
      )}
      {writable && (
        <div className="gov-save">
          {typeof props.reasonKey === "string" && (
            <label>
              {t(props.reasonKey)}
              <Input
                required
                minLength={5}
                maxLength={500}
                value={reason}
                disabled={pending}
                onChange={(event) => {
                  setReason(event.target.value);
                  setNotice(undefined);
                }}
              />
            </label>
          )}
          <Button type="submit" disabled={disabled}>
            {t(String(props.saveLabelKey))}
          </Button>
        </div>
      )}
      {notice && (
        <p role={notice.saved ? "status" : "alert"}>
          {t(notice.key, {
            field: notice.fieldKey && t(notice.fieldKey),
            constraint: notice.constraint,
          })}
        </p>
      )}
    </form>
  );
}
