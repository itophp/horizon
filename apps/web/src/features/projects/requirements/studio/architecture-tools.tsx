import type { ReactNode } from "react";
import { Link2, Link2Off, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import type { BusinessObject, Field, Page } from "../model";
import {
  removeRow,
  sharedDefinition,
  toggleReference,
  type ArchitectureKind,
} from "./architecture-actions";
import type { PanelProps } from "./architecture-cells";
import { useStudio } from "./i18n";

export function RowTools({
  doc,
  flow,
  onChange,
  kind,
  row,
  all,
  children,
}: PanelProps & {
  kind: ArchitectureKind;
  row: BusinessObject | Field | Page;
  all: boolean;
  children?: ReactNode;
}) {
  const t = useStudio();
  const { name, id } = row;
  const used =
    kind === "pages"
      ? flow.pageIds?.includes(id)
      : flow.objectIds?.includes(id);
  const shared = kind !== "fields" && sharedDefinition(doc, flow, kind, id);
  const sharedField =
    "objectId" in row &&
    doc.flows.filter((f) => f.objectIds?.includes(row.objectId)).length > 1;
  const remove = t(
    shared
      ? "archUnlink"
      : kind === "pages"
        ? "archDeletePage"
        : kind === "objects"
          ? "archDeleteObject"
          : sharedField
            ? "archSharedField"
            : "archDeleteField",
    { name },
  );
  const link = t(used ? "archUnlink" : "archLinkAction", { name });
  return (
    <div className="oa-arch-actions">
      {all && kind !== "fields" && (
        <Button
          variant="ghost"
          type="button"
          size="xs"
          aria-label={link}
          title={link}
          aria-pressed={!!used}
          onClick={() => onChange(toggleReference(doc, flow, kind, id))}
        >
          {used ? <Link2Off /> : <Link2 />}
          {t(used ? "archLinked" : "archLink")}
        </Button>
      )}
      {children}
      {(!shared || (used && !all)) && (
        <Button
          variant="ghost"
          type="button"
          size="icon-xs"
          title={remove}
          aria-label={remove}
          onClick={() => onChange(removeRow(doc, flow, kind, id))}
        >
          {shared ? <Link2Off /> : <Trash2 />}
        </Button>
      )}
    </div>
  );
}
