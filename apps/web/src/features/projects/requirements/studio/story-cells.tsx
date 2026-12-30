import { useRef, useState } from "react";
import { Plus, CornerDownLeft } from "lucide-react";
import { useController, useFormContext } from "react-hook-form";
import { StatusPicker } from "./development-status";
import { StoryModulePicker } from "./story-module-picker";
import type { StoryEntry } from "./story-entry";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { TableCell, TableFooter, TableRow } from "@/components/ui/table";
import type { Story, RequirementDocument } from "../model";
import { appendStories, parseStoryRows, type StoryInput } from "./story-rows";
import { useStudio } from "./i18n";

export const visibleStoryFields = ["name", "role", "description"] as const;
type Field = (typeof visibleStoryFields)[number];

export function StoryValue({
  story,
  field,
  label,
  readOnly,
  onCommit,
}: {
  story: Story;
  field: Field | "source" | "acceptance";
  label: string;
  readOnly: boolean;
  onCommit: (story: Story) => void;
}) {
  const t = useStudio();
  const [editing, edit] = useState(false);
  const [invalid, warn] = useState(false);
  const finishing = useRef(false);
  const value = story[field] ?? "";
  // The grid shows a short excerpt. The editor always receives the original Markdown.
  const preview =
    field === "description"
      ? value
          .replace(/^#{1,6}[ \t]+[^\n]+\n+/, "")
          .split(/\n#{1,6}[ \t]+/, 1)[0] || value
      : value;
  const title = t("storyInput", { name: story.name, column: label });
  const Control = field === "name" || field === "role" ? Input : Textarea;

  function finish(
    el: HTMLInputElement | HTMLTextAreaElement,
    cancel = false,
    delta = 0,
  ) {
    if (finishing.current) return;
    if (cancel) warn(false);
    const next = Control === Input ? el.value.trim() : el.value;
    if (!cancel && field === "name" && !next) {
      warn(true);
      if (document.activeElement === el) return;
    }
    finishing.current = true;
    edit(false);
    if (!cancel && (field !== "name" || next) && next !== value)
      onCommit({ ...story, [field]: next });
    if (delta) {
      const cells = Array.from(
        el.closest("table")!.querySelectorAll<HTMLElement>("[data-story-edit]"),
      );
      const target = cells[cells.indexOf(el) + delta];
      if (target instanceof HTMLButtonElement) target.click();
      else target?.focus();
    }
  }
  return (
    <>
      {readOnly ? (
        <span className="oa-story-value" title={value}>
          <span>{preview || "—"}</span>
        </span>
      ) : editing ? (
        <Control
          autoFocus
          rows={2}
          data-story-edit=""
          aria-label={title}
          aria-invalid={invalid}
          defaultValue={value}
          onFocus={(e) => e.currentTarget.select()}
          onChange={() => warn(false)}
          onBlur={(e) => finish(e.currentTarget)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (
              e.key === "Escape" ||
              e.key === "Tab" ||
              (e.key === "Enter" && (!e.shiftKey || Control === Input))
            ) {
              e.preventDefault();
              e.stopPropagation();
              finish(
                e.currentTarget,
                e.key === "Escape",
                e.key === "Tab" ? (e.shiftKey ? -1 : 1) : 0,
              );
            }
          }}
        />
      ) : (
        <Button
          variant="ghost"
          title={value}
          type="button"
          className="oa-story-value"
          data-story-edit=""
          aria-label={title}
          onClick={() => {
            finishing.current = false;
            warn(false);
            edit(true);
          }}
        >
          <span>{preview || "—"}</span>
        </Button>
      )}
      {invalid && <small role="alert">{t("required")}</small>}
    </>
  );
}

export function NewStoryRow({
  doc,
  headers,
  appId,
  onAdd,
}: {
  doc: RequirementDocument;
  headers: Record<Field, string>;
  appId?: string;
  onAdd: (next: RequirementDocument) => void;
}) {
  const t = useStudio();
  const footer = useRef<HTMLTableSectionElement>(null);
  const { field: module } = useController<StoryEntry, "appId">({
    name: "appId",
  });
  const { field: status } = useController<StoryEntry, "developmentStatus">({
    name: "developmentStatus",
  });
  const {
    register,
    handleSubmit,
    getValues,
    setFocus,
    reset,
    setError,
    formState: { errors },
  } = useFormContext<StoryEntry>();
  function add(rows: StoryInput[]) {
    onAdd(appendStories(doc, rows, appId));
    reset();
    requestAnimationFrame(() => {
      setFocus("name");
      const scroll = footer.current?.closest('[data-slot="table-container"]');
      if (scroll) scroll.scrollTop = scroll.scrollHeight;
    });
  }
  function submit() {
    return handleSubmit((row) => add([row]))();
  }
  return (
    <TableFooter
      ref={footer}
      onKeyDown={(e) => {
        if (
          e.nativeEvent.isComposing ||
          !(
            e.target instanceof HTMLInputElement ||
            e.target instanceof HTMLTextAreaElement
          )
        )
          return;
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          reset();
          setFocus("name");
        } else if (
          e.key === "Enter" &&
          (!e.shiftKey || e.target instanceof HTMLInputElement)
        ) {
          e.preventDefault();
          e.stopPropagation();
          void submit();
        }
      }}
    >
      <TableRow>
        <TableCell>
          <label className="oa-story-add">
            <Plus aria-hidden="true" />
            <Input
              {...register("name")}
              data-story-edit=""
              aria-label={headers.name}
              placeholder={t("newStoryTitle")}
              autoComplete="off"
              aria-invalid={!!errors.name}
              onPaste={(e) => {
                const raw = e.clipboardData.getData("text/plain");
                if (!/[\t\r\n]/.test(raw)) return;
                e.preventDefault();
                if (Object.values(getValues()).some((v) => v?.trim())) {
                  setError("name", { type: "storyPasteBusy" });
                  return;
                }
                const rows = parseStoryRows(raw);
                if (!rows) setError("name", { type: "storyPasteError" });
                else add(rows);
              }}
            />
          </label>
        </TableCell>
        <TableCell>
          <Input
            {...register("role")}
            aria-label={headers.role}
            placeholder={headers.role}
          />
        </TableCell>
        <TableCell data-field="appId">
          <StoryModulePicker
            doc={doc}
            label={t("storyModule")}
            value={module.value ?? appId}
            onChange={module.onChange}
          />
        </TableCell>
        <TableCell>
          <Textarea
            {...register("description")}
            rows={1}
            aria-label={headers.description}
            placeholder={t("newStoryContent")}
          />
        </TableCell>
        <TableCell aria-hidden="true" />
        <TableCell>
          <StatusPicker
            label={t("developmentStatus")}
            value={status.value || undefined}
            onChange={(value) => status.onChange(value ?? "")}
          />
        </TableCell>
        <TableCell>
          <Button size="xs" type="button" onClick={() => void submit()}>
            <CornerDownLeft />
            {t("storyAppend")}
          </Button>
        </TableCell>
      </TableRow>
      {errors.name && (
        <TableRow>
          <TableCell colSpan={visibleStoryFields.length + 4}>
            <small role="alert">
              {errors.name.type === "storyPasteBusy"
                ? t("storyPasteBusy")
                : errors.name.type === "storyPasteError"
                  ? t("storyPasteError")
                  : t("required")}
            </small>
          </TableCell>
        </TableRow>
      )}
    </TableFooter>
  );
}
