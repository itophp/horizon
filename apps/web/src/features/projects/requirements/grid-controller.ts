import {
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ClipboardEvent,
  type KeyboardEvent,
} from "react";
import { useTranslation } from "react-i18next";
import type { GridProps, Step } from "./model";
import {
  bounds,
  cellValue,
  columns,
  copyCells,
  gridIndex,
  grouped,
  previewPaste,
  type Column,
  type PastePreview,
  type Selection,
} from "./grid-data";
interface Edit {
  step: Step;
  key: "name" | "role" | "appId";
  value: string;
  formula: boolean;
}
const toggle = <T>(values: T[], value: T) =>
  values.includes(value)
    ? values.filter((k) => k !== value)
    : [...values, value];

function reveal(table: HTMLTableElement | null, focus: boolean) {
  const cell = table?.querySelector<HTMLElement>("[data-active=true]");
  const scroll = table?.parentElement;
  if (!cell || !scroll) return;
  if (focus) cell.focus({ preventScroll: true });
  const rect = cell.getBoundingClientRect(),
    frame = scroll.getBoundingClientRect();
  const top = table?.tHead?.getBoundingClientRect().bottom ?? frame.top;
  if (rect.top < top) scroll.scrollTop -= top - rect.top;
  else if (rect.bottom > frame.bottom)
    scroll.scrollTop += rect.bottom - frame.bottom;
  if (getComputedStyle(cell).position === "sticky") return;
  const frozen = Array.from(
    table?.tHead?.querySelectorAll("[data-column=id],[data-column=name]") ?? [],
  ).filter((column) => getComputedStyle(column).position === "sticky");
  const left = frozen.at(-1)?.getBoundingClientRect().right ?? frame.left;
  if (rect.left < left) scroll.scrollLeft -= left - rect.left;
  else if (rect.right > frame.right)
    scroll.scrollLeft += Math.min(rect.right - frame.right, rect.left - left);
}

export function useStepGrid(props: GridProps) {
  const { doc, steps, selectedId, readOnly, onSelect, onEdit, onChange } =
    props;
  const { t } = useTranslation();
  const [matrix, setMatrix] = useState(false);
  const [hidden, setHidden] = useState<string[]>([]);
  const [excluded, setExcluded] = useState<Column[]>([]);
  const [editing, setEditing] = useState<Edit>();
  const [preview, setPreview] = useState<PastePreview>();
  const [notice, setNotice] = useState("");
  const [cursor, setCursor] = useState<Selection>({
    id: selectedId,
    key: "name",
  });
  const table = useRef<HTMLTableElement>(null);
  const returnFocus = useRef(false);
  const groups = useMemo(() => grouped(doc, steps), [doc, steps]);
  const rows = useMemo(
    () => groups.flatMap((g) => (hidden.includes(g.flow.id) ? [] : g.rows)),
    [groups, hidden],
  );
  const db = useMemo(() => gridIndex(doc), [doc]);
  const keys = useMemo(
    () => columns.filter((key) => !excluded.includes(key)),
    [excluded],
  );
  // A graph jump selects by stable ID, expands the destination and does not echo another selection.
  if (cursor.id !== selectedId) {
    setCursor({ id: selectedId, key: "name" });
    const group = db.steps.get(selectedId)?.flowId;
    if (group && hidden.includes(group))
      setHidden(hidden.filter((id) => id !== group));
    setMatrix(false);
    setEditing(undefined);
    setNotice("");
  }
  const active = rows.find((row) => row.id === cursor.id) ?? rows[0];
  const key = keys.includes(cursor.key) ? cursor.key : "name";
  const area = bounds(rows, keys, {
    id: active?.id ?? "",
    key,
    anchor: cursor.anchor,
  });
  const edit =
    !readOnly && editing?.step.id === active?.id && editing?.key === key
      ? editing
      : undefined;
  const value = active ? cellValue(active, key, db, t) : "";
  const canWrite = !!active && !readOnly && (key === "name" || key === "role");
  useLayoutEffect(() => {
    const focus = returnFocus.current;
    returnFocus.current = false;
    if (!matrix && !edit) reveal(table.current, focus && !preview);
  }, [cursor, active?.id, key, matrix, edit, preview]);
  function reset() {
    returnFocus.current = true;
    setCursor((c) => ({ id: c.id, key: c.key }));
    setEditing(undefined);
    setNotice("");
  }
  function select(step: Step, column: Column, extend: boolean) {
    returnFocus.current = true;
    setNotice("");
    setCursor({
      id: step.id,
      key: column,
      anchor: extend ? (cursor.anchor ?? { id: active.id, key }) : undefined,
    });
    if (step.id !== selectedId) onSelect(step.id);
  }
  function move(dx: number, dy: number, extend = false, tab = false) {
    let x = keys.indexOf(key) + dx,
      y = rows.indexOf(active) + dy;
    if (tab && x >= keys.length) {
      x = 0;
      y++;
    }
    if (tab && x < 0) {
      x = keys.length - 1;
      y--;
    }
    if (rows[y] && keys[x]) select(rows[y], keys[x], extend);
    else reveal(table.current, true);
  }
  function begin(step: Step, k: Column, letter?: string) {
    if (!readOnly && (k === "name" || k === "role" || k === "appId")) {
      if (k === "appId" && !doc.apps.length) {
        setNotice(t("projects:grid.noApp"));
        return;
      }
      setEditing({ step, key: k, value: letter ?? step[k], formula: false });
    } else if (k === "source" || k === "description") {
      const story = step.storyIds[0];
      if (story && db.storyIds.has(story)) props.onStory(story);
      else onEdit(step.id, "links");
    } else
      onEdit(
        step.id,
        k === "edges" ? "edges" : k === "id" ? undefined : "links",
      );
  }
  function commit(raw?: string) {
    if (!edit) return true;
    const text = (raw ?? edit.value).trim();
    const old = db.steps.get(edit.step.id);
    reset();
    if (!old || old[edit.key] !== edit.step[edit.key]) {
      setNotice(t("projects:grid.changed"));
      return false;
    }
    if (edit.key === "name" && !text) {
      setNotice(t("projects:grid.required"));
      return false;
    }
    if (text !== old[edit.key])
      onChange({
        ...doc,
        steps: doc.steps.map((s) =>
          s.id === old.id ? { ...s, [edit.key]: text } : s,
        ),
      });
    return true;
  }
  function editorKey(e: KeyboardEvent<HTMLInputElement>) {
    e.stopPropagation();
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    if (e.key === "Escape") {
      e.preventDefault();
      reset();
      return;
    }
    if (e.key !== "Enter" && e.key !== "Tab") return;
    e.preventDefault();
    const sign = e.shiftKey ? -1 : 1;
    if (commit(e.currentTarget.value))
      move(
        e.key === "Tab" ? sign : 0,
        e.key === "Enter" ? sign : 0,
        false,
        true,
      );
  }
  function keyDown(e: KeyboardEvent) {
    if (
      edit ||
      e.nativeEvent.isComposing ||
      e.keyCode === 229 ||
      !(e.target as HTMLElement).matches("[role=gridcell]")
    )
      return;
    const moves: Record<string, [number, number]> = {
      ArrowLeft: [-1, 0],
      ArrowRight: [1, 0],
      ArrowUp: [0, -1],
      ArrowDown: [0, 1],
      Tab: [e.shiftKey ? -1 : 1, 0],
    };
    const dir = moves[e.key];
    if (e.key === "Tab") {
      const end = e.shiftKey ? 0 : -1;
      if (key === keys.at(end) && active === rows.at(end)) return;
    }
    if (dir) {
      e.preventDefault();
      move(...dir, e.shiftKey && e.key !== "Tab", e.key === "Tab");
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "f") {
      e.preventDefault();
      props.onFilter();
    } else if (e.key === "Escape") {
      e.preventDefault();
      reset();
    } else if (e.key === "F2" || e.key === "Enter") {
      e.preventDefault();
      begin(active, key);
    } else if (
      !readOnly &&
      (e.ctrlKey || e.metaKey) &&
      ["z", "y"].includes(e.key.toLowerCase())
    ) {
      e.preventDefault();
      if (e.shiftKey || e.key.toLowerCase() === "y") {
        if (props.canRedo) props.onRedo();
      } else if (props.canUndo) props.onUndo();
    } else if (
      canWrite &&
      e.key.length === 1 &&
      !e.altKey &&
      !e.metaKey &&
      !e.ctrlKey
    ) {
      e.preventDefault();
      begin(active, key, e.key);
    }
  }
  function copy(e: ClipboardEvent) {
    if (edit || area.top < 0) return;
    e.preventDefault();
    e.clipboardData.setData("text/plain", copyCells(rows, keys, area, db, t));
  }
  function paste(e: ClipboardEvent) {
    if (edit || area.top < 0) return;
    e.preventDefault();
    if (readOnly) {
      setNotice(t("projects:grid.readOnly"));
      return;
    }
    setPreview(
      previewPaste(
        doc,
        rows,
        keys,
        area,
        e.clipboardData.getData("text/plain"),
        t,
      ),
    );
  }
  return {
    matrix,
    setMatrix,
    hidden,
    edit,
    setEditing,
    preview,
    setPreview,
    notice,
    table,
    groups,
    db,
    keys,
    active,
    key,
    area,
    value,
    canWrite,
    reset,
    select,
    begin,
    commit,
    editorKey,
    keyDown,
    copy,
    paste,
    toggleColumn: (column: Column) => {
      setExcluded((list) => toggle(list, column));
      reset();
    },
    toggleGroup: (flow: string) => {
      setHidden((list) => toggle(list, flow));
      const next =
        active?.flowId === flow
          ? rows.find((r) => r.flowId !== flow)
          : undefined;
      setCursor({ id: next?.id ?? selectedId, key });
      if (next) onSelect(next.id);
    },
  };
}
