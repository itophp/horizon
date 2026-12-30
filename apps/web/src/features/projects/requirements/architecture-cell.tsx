import { useState, type KeyboardEvent } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import type { ArchitectureProps, ArchitectureRow } from "./architecture-data";
import { updateRow } from "./state";
type EditColumn = "name" | "role" | "kind" | "rule" | "source";

export function ArchitectureCell({
  doc,
  kind,
  readOnly,
  onSelect,
  onChange,
  record,
  header,
}: Pick<
  ArchitectureProps,
  "doc" | "kind" | "readOnly" | "onSelect" | "onChange"
> & {
  record: ArchitectureRow["record"];
  header: "page" | "field" | Exclude<EditColumn, "name">;
}) {
  const { t } = useTranslation("projects");
  const column = header === "page" || header === "field" ? "name" : header;
  const [editor, setEditor] = useState<{
    value: string;
    original: typeof doc;
  }>();
  const text =
    column === "role" ? ("role" in record ? record.role : "") : record[column];
  const title = t("architecture.cell", {
    name: record.name,
    column: t("architecture." + header),
  });
  if (!readOnly && editor?.original === doc) {
    const value = column === "name" ? editor.value.trim() : editor.value;
    const invalid = column === "name" && !value;
    function apply() {
      if (invalid) return;
      setEditor(undefined);
      if (value !== text)
        onChange(updateRow(doc, kind, { ...record, [column]: value }));
    }
    const Control = column === "source" || column === "rule" ? Textarea : Input;
    return (
      <>
        <Control
          autoFocus
          aria-label={title}
          aria-invalid={invalid}
          value={editor.value}
          onChange={(event) =>
            setEditor({ ...editor, value: event.target.value })
          }
          onBlur={apply}
          onKeyDown={(event: KeyboardEvent) => {
            if (event.nativeEvent.isComposing) return;
            if (event.key === "Escape") {
              event.preventDefault();
              event.stopPropagation();
              setEditor(undefined);
            }
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              apply();
            }
          }}
        />
        {invalid && (
          <span role="alert" className="text-destructive">
            {t("architecture.required")}
          </span>
        )}
      </>
    );
  }
  const begin = () => {
    if (!readOnly) setEditor({ value: text, original: doc });
  };
  return (
    <Button
      type="button"
      variant="ghost"
      size="xs"
      className="architecture-text"
      title={text}
      aria-label={title}
      onClick={() => onSelect(record.id)}
      onDoubleClick={begin}
      onKeyDown={(e) => {
        if (e.key === "F2") {
          e.preventDefault();
          begin();
        }
      }}
    >
      {text || "—"}
    </Button>
  );
}
