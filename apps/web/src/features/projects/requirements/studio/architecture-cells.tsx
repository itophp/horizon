import { useRef, useState } from "react";
import { CornerDownLeft, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { MarkdownDisplay } from "@/features/application-runtime/markdown";
import type {
  BusinessObject,
  Field,
  Flow,
  Page,
  RequirementDocument,
} from "../model";
import { updateRow } from "../state";
import {
  addArchitectureRows,
  type ArchitectureKind,
} from "./architecture-actions";
import { parseRows } from "./clipboard";
import { useStudio } from "./i18n";

export interface PanelProps {
  doc: RequirementDocument;
  flow: Flow;
  readOnly: boolean;
  onChange: (doc: RequirementDocument) => void;
}

export function InlineCell({
  doc,
  readOnly,
  onChange,
  kind,
  row,
  description = false,
}: Pick<PanelProps, "doc" | "readOnly" | "onChange"> & {
  kind: ArchitectureKind;
  row: Page | BusinessObject | Field;
  description?: boolean;
}) {
  const t = useStudio();
  const [draft, setDraft] = useState<string>();
  const cell = useRef<HTMLDivElement>(null);
  const title = t(description ? "archEditRule" : "archEditName", {
    name: row.name,
  });
  const value = description
    ? "rule" in row
      ? row.rule
      : (row.description ?? "")
    : row.name;
  function finish(cancel: boolean, move?: number) {
    const text = draft?.trim() ?? "";
    if (!cancel && text !== value && (description || text)) {
      const key = description
        ? kind === "objects"
          ? "description"
          : "rule"
        : "name";
      onChange(updateRow(doc, kind, { ...row, [key]: text }));
    }
    setDraft(undefined);
    if (move === undefined || !cell.current) return;
    const section = cell.current.closest("section")!;
    const cells = Array.from(section.querySelectorAll("[data-arch-cell]"));
    const target = cells[cells.indexOf(cell.current) + move];
    requestAnimationFrame(() => {
      const button = target?.querySelector("button");
      button?.focus();
      if (move) button?.click();
      if (!target && move > 0)
        section
          .querySelector<HTMLInputElement>("input[data-arch-quick]")
          ?.focus();
    });
  }
  return (
    <div ref={cell} data-arch-cell="">
      {!readOnly && draft !== undefined ? (
        <Textarea
          autoFocus
          rows={description ? 3 : 2}
          aria-label={title}
          aria-invalid={!description && !draft.trim()}
          value={draft}
          onFocus={(e) => e.currentTarget.select()}
          onBlur={() => finish(false)}
          onChange={(e) => setDraft(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (
              e.key === "Escape" ||
              e.key === "Tab" ||
              (e.key === "Enter" && !e.shiftKey)
            ) {
              e.preventDefault();
              e.stopPropagation();
              finish(
                e.key === "Escape",
                e.key === "Tab" ? (e.shiftKey ? -1 : 1) : 0,
              );
            }
          }}
        />
      ) : (
        <>
          {kind === "pages" && description ? (
            <MarkdownDisplay value={value} />
          ) : (
            value
          )}
          {!readOnly && (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              aria-label={title}
              onClick={() => setDraft(value)}
              onKeyDown={(e) => {
                if (e.key === "F2") {
                  e.preventDefault();
                  setDraft(value);
                }
              }}
            />
          )}
        </>
      )}
    </div>
  );
}

export function QuickRow({
  doc,
  flow,
  kind,
  objectId,
  onChange,
}: Omit<PanelProps, "readOnly"> & {
  kind: ArchitectureKind;
  objectId?: string;
}) {
  const t = useStudio();
  const [drafts, setDrafts] = useState<Record<string, [string, string]>>({});
  const [notice, setNotice] = useState<
    "archEmptyName" | "archPaste" | "archReused"
  >();
  const input = useRef<HTMLInputElement>(null);
  const target = objectId ?? kind;
  const [name, description] = drafts[target] ?? ["", ""];
  const action = t(
    kind === "pages"
      ? "archQuickPage"
      : kind === "objects"
        ? "archQuickObject"
        : "archQuickField",
  );
  function draft(a: string, b: string) {
    setDrafts({ ...drafts, [target]: [a, b] });
    setNotice(undefined);
  }
  function append(rows: string[][]) {
    if (!rows.length || rows.some((row) => !row[0]?.trim())) {
      setNotice(rows.length > 1 ? "archPaste" : "archEmptyName");
      input.current?.focus();
      return;
    }
    const entries = rows.map(([name, ...rule]) => ({
      name: name.trim(),
      description: rule.join(" ").trim(),
    }));
    const next = addArchitectureRows(doc, flow, kind, entries, objectId);
    onChange(next);
    draft("", "");
    if (
      kind === "objects" &&
      next.objects.length < doc.objects.length + entries.length
    )
      setNotice("archReused");
    const section = input.current?.closest("section");
    input.current?.focus({ preventScroll: true });
    requestAnimationFrame(() => {
      const rows = section?.querySelectorAll(
        kind === "fields" ? "tr[data-arch-field]" : "tbody tr",
      );
      rows?.[rows.length - 1]?.scrollIntoView?.({ block: "nearest" });
    });
  }
  return (
    <div
      className="oa-arch-quick"
      onKeyDown={(e) => {
        if (e.nativeEvent.isComposing) return;
        if (e.key === "Escape") draft("", "");
        if (
          e.key === "Enter" &&
          !e.shiftKey &&
          e.target instanceof HTMLElement &&
          e.target.matches("input,textarea")
        ) {
          e.preventDefault();
          append([[name, description]]);
        }
      }}
    >
      <label>
        <Plus aria-hidden="true" />
        <Input
          ref={input}
          data-arch-quick=""
          value={name}
          aria-label={t("archQuickName", { action })}
          placeholder={action}
          onChange={(e) => draft(e.target.value, description)}
          onPaste={(e) => {
            const raw = e.clipboardData
              .getData("text/plain")
              .replace(/\r\n?/g, "\n");
            if (!/[\t\n]/.test(raw)) return;
            e.preventDefault();
            append(parseRows(raw));
          }}
        />
      </label>
      <div>
        <Textarea
          rows={1}
          aria-label={t("archQuickDescription", { action })}
          placeholder={t("archHint")}
          value={description}
          onChange={(e) => draft(name, e.target.value)}
        />
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={t("archQuickButton", { action })}
          onClick={() => append([[name, description]])}
        >
          <CornerDownLeft />
        </Button>
      </div>
      {notice && <small role="status">{t(notice)}</small>}
    </div>
  );
}
