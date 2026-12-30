import { Card } from "@/components/ui/card";
import { useRef, useState, useEffect, type KeyboardEvent } from "react";
import { ListOrdered, CornerDownLeft, Pencil, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Textarea } from "@/components/ui/textarea";
import type { Flow, RequirementDocument as Doc, Step } from "../model";
import { updateRow } from "../state";
import { parseRows } from "./clipboard";
import { appendNodes, type NewNode } from "./operations";
import { useStudio } from "./i18n";

const columns = ["name", "description", "role", "appId"] as const;
const labels = ["step", "description", "role", "app"] as const;
type Props = {
  doc: Doc;
  flow: Flow;
  steps: Step[];
  selectedId: string;
  readOnly: boolean;
  onChange: (doc: Doc) => void;
  onSelect: (id: string) => void;
  onEdit: (step: Step) => void;
};
export function StepSheet({
  doc,
  flow,
  steps,
  selectedId,
  readOnly,
  onChange,
  onSelect,
  onEdit,
}: Props) {
  const t = useStudio();
  const [editing, edit] = useState("");
  const [error, showError] = useState("");
  const [entry, setEntry] = useState(0);
  const table = useRef<HTMLDivElement>(null);
  const quick = useRef<HTMLFormElement>(null);
  const finishing = useRef(false);
  useEffect(() => {
    const row = table.current?.querySelector<HTMLElement>(
      '[aria-selected="true"]',
    );
    row?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [selectedId]);
  useEffect(() => {
    if (entry) quick.current?.querySelector("input")?.focus();
  }, [entry]);
  function modify(s: Step, delta: Partial<Step>) {
    if (readOnly) return;
    onChange(updateRow(doc, "steps", { ...s, ...delta }));
  }
  function start(s: Step, col: number) {
    if (readOnly) return;
    onSelect(s.id);
    showError("");
    finishing.current = false;
    if (col === 3) {
      table.current?.querySelectorAll("select")[steps.indexOf(s)]?.focus();
      return;
    }
    edit(s.id + ":" + col);
  }
  function moveFrom(s: Step, col: number, delta: number) {
    const index = steps.indexOf(s) * columns.length + col + delta;
    const target =
      table.current?.querySelectorAll<HTMLElement>('[role="gridcell"]')[index];
    if (!target) {
      if (delta > 0) quick.current?.querySelector("input")?.focus();
      return;
    }
    target.focus();
    if (delta)
      start(steps[Math.floor(index / columns.length)], index % columns.length);
  }
  function cell(s: Step, col: number) {
    const key = columns[col],
      value = s[key] ?? "",
      label = t(labels[col]);
    const active = editing === s.id + ":" + col && !readOnly;
    const finish = (value: string, cancel = false, move?: number) => {
      if (finishing.current) return;
      finishing.current = true;
      const next = value.trim();
      if (!cancel && next !== (s[key] ?? "")) {
        if (key === "name" && !next) showError(t("required"));
        else modify(s, { [key]: next });
      }
      edit("");
      if (move !== undefined) moveFrom(s, col, move);
    };
    function keys(e: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) {
      if (e.nativeEvent.isComposing) return;
      if (
        e.key === "Tab" ||
        e.key === "Escape" ||
        (e.key === "Enter" && !e.shiftKey)
      ) {
        e.preventDefault();
        e.stopPropagation();
        finish(
          e.currentTarget.value,
          e.key === "Escape",
          e.key === "Tab" ? (e.shiftKey ? -1 : 1) : 0,
        );
      }
    }
    const input = {
      "aria-label": label,
      autoFocus: true,
      defaultValue: value,
      onFocus: (e: React.FocusEvent<HTMLInputElement | HTMLTextAreaElement>) =>
        e.target.select(),
      onKeyDown: keys,
      onBlur: (e: React.FocusEvent<HTMLInputElement | HTMLTextAreaElement>) =>
        finish(e.target.value),
    };
    return (
      <div
        key={key}
        role="gridcell"
        aria-label={s.id + ", " + label}
        tabIndex={col === 3 ? -1 : 0}
        className={active ? "oa-cell editing" : "oa-cell"}
        onKeyDown={(e) => {
          if (e.target === e.currentTarget && ["F2", "Enter"].includes(e.key)) {
            e.preventDefault();
            start(s, col);
          }
        }}
        onDoubleClick={(e) => {
          if (!(e.target as Element).closest("button,select,input,textarea"))
            start(s, col);
        }}
      >
        {key === "name" && <small>{steps.indexOf(s) + 1}</small>}
        {key === "appId" ? (
          <NativeSelect
            className="w-full min-w-0"
            aria-label={t("appOf", { name: s.name })}
            value={s.appId}
            disabled={readOnly}
            onFocus={() => onSelect(s.id)}
            onChange={(e) => modify(s, { appId: e.target.value })}
            onKeyDown={(e) => {
              if (e.key !== "Tab" || e.nativeEvent.isComposing || readOnly)
                return;
              e.preventDefault();
              moveFrom(s, col, e.shiftKey ? -1 : 1);
            }}
          >
            {apps}
          </NativeSelect>
        ) : active ? (
          key === "role" ? (
            <Input {...input} />
          ) : (
            <Textarea {...input} rows={key === "description" ? 4 : 2} />
          )
        ) : (
          <span>{value || "—"}</span>
        )}
        {key === "description" && !readOnly && !active && (
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            className="oa-action oa-pencil"
            title={t("editNamed", { name: s.name })}
            aria-label={t("editNamed", { name: s.name })}
            onClick={() => onEdit(s)}
          >
            <Pencil />
          </Button>
        )}
      </div>
    );
  }
  const apps = doc.apps.map((a) => (
    <NativeSelectOption key={a.id} value={a.id}>
      {a.name}
    </NativeSelectOption>
  ));
  function add(rows: NewNode[]) {
    if (rows.some((row) => !row.name)) {
      showError(t("required"));
      quick.current?.querySelector("input")?.focus();
      return;
    }
    const next = appendNodes(doc, flow, rows);
    showError("");
    onChange(next.doc);
    onSelect(next.id);
    setEntry((n) => n + 1);
  }
  function submit() {
    const data = new FormData(quick.current!);
    const get = (key: string) => String(data.get(key) ?? "").trim();
    add([
      {
        name: get("name"),
        description: get("description"),
        role: get("role"),
        appId: get("appId"),
      },
    ]);
  }
  return (
    <Card size="sm" variant="flush" render={<section />} className="oa-sheet">
      <header className="oa-bar">
        <ListOrdered aria-hidden="true" />
        <strong>{t("flow")}</strong>
        <small>{steps.length}</small>
        {!readOnly && <small className="oa-help">{t("tableHelp")}</small>}
      </header>
      <div className="oa-sheet-inner">
        <div
          className="oa-step-grid"
          role="grid"
          aria-readonly={readOnly}
          aria-label={t("flow")}
          ref={table}
        >
          <div role="row" className="oa-step-row oa-head">
            {labels.map((k) => (
              <div key={k} role="columnheader">
                {t(k)}
              </div>
            ))}
          </div>
          {steps.map((s) => (
            <div
              role="row"
              className="oa-step-row"
              key={s.id}
              aria-selected={selectedId === s.id}
              onClick={() => onSelect(s.id)}
            >
              {columns.map((_, i) => cell(s, i))}
            </div>
          ))}
        </div>
        {!readOnly && (
          <form
            key={entry}
            ref={quick}
            className="oa-step-row oa-step-quick"
            onSubmit={(e) => {
              e.preventDefault();
              submit();
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Escape") {
                setEntry((n) => n + 1);
                showError("");
              }
              if (
                e.key === "Enter" &&
                !e.shiftKey &&
                (e.target instanceof HTMLInputElement ||
                  e.target instanceof HTMLTextAreaElement)
              ) {
                e.preventDefault();
                submit();
              }
            }}
          >
            <label>
              <Plus />
              <Input
                name="name"
                aria-label={t("addStep")}
                placeholder={t("addStep")}
                onPaste={(e) => {
                  const raw = e.clipboardData.getData("text/plain");
                  if (!/[\t\r\n]/.test(raw) || !raw.trim()) return;
                  e.preventDefault();
                  const cells = parseRows(raw);
                  if (cells.some((r) => r.slice(4).some(Boolean)))
                    return showError(t("extraColumns"));
                  const rows: NewNode[] = [];
                  for (const [
                    name,
                    description = "",
                    role = "",
                    app,
                  ] of cells) {
                    const appId = app
                      ? doc.apps.find((a) => a.name === app)?.id
                      : flow.appId;
                    if (!appId)
                      return showError(t("missingApp", { name: app }));
                    rows.push({ name, description, role, appId });
                  }
                  if (rows.length) add(rows);
                }}
              />
            </label>
            <Textarea
              className="min-h-0"
              rows={1}
              name="description"
              placeholder={t("quickDescription")}
              aria-label={t("quickDescription")}
            />
            <Input name="role" placeholder={t("role")} aria-label={t("role")} />
            <div>
              <NativeSelect
                className="w-full min-w-0"
                name="appId"
                defaultValue={flow.appId}
                aria-label={t("app")}
              >
                {apps}
              </NativeSelect>
              <Button
                variant="ghost"
                size="icon-xs"
                className="oa-action"
                type="submit"
                aria-label={t("addStep")}
              >
                <CornerDownLeft />
              </Button>
            </div>
          </form>
        )}
      </div>
      {error && <div role="alert">{error}</div>}
    </Card>
  );
}
