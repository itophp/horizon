import { useTranslation } from "react-i18next";
import { SquareArrowOutUpRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import type { ArchitectureProps, ArchitectureRow } from "./architecture-data";

export function Trace({
  doc,
  kind,
  readOnly,
  row,
  onSelect,
  onEdit,
  onStep,
  onStory,
  onRef,
}: ArchitectureProps & { row: ArchitectureRow }) {
  const { t } = useTranslation("projects");
  const { record, group, related, direct, indirect, stories, flows } = row;
  function links(
    label: string,
    items: { id: string; name: string }[],
    pick: (id: string) => void,
  ) {
    return (
      <div className="architecture-path">
        <dt>{label}</dt>
        <dd className="architecture-links">
          {items.length
            ? items.map((item) => (
                <Button
                  key={item.id}
                  type="button"
                  variant="link"
                  size="xs"
                  aria-pressed={item === record ? true : undefined}
                  onClick={() => pick(item.id)}
                >
                  {item.name}
                </Button>
              ))
            : t("architecture.none")}
        </dd>
      </div>
    );
  }
  return (
    <section className="architecture-trace" aria-label={record.name}>
      <header>
        <strong>
          {t("architecture.row", { id: record.id, name: record.name })}
        </strong>
        <small>{record.version}</small>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={() => onEdit(kind, record.id)}
        >
          {t(readOnly ? "architecture.view" : "architecture.edit")}
          <SquareArrowOutUpRight />
        </Button>
      </header>
      {record.rule && <p>{record.rule}</p>}
      <dl>
        {group &&
          links(
            t(
              kind === "pages"
                ? "architecture.application"
                : "architecture.object",
            ),
            [group],
            (id) => onEdit(kind === "pages" ? "apps" : "objects", id),
          )}
        {kind === "fields" &&
          group &&
          links(
            t("architecture.fieldsInObject"),
            doc.fields.filter((f) => f.objectId === group.id),
            onSelect,
          )}
        {links(
          t(
            kind === "pages"
              ? "architecture.usedFields"
              : "architecture.usedPages",
          ),
          related,
          (id) => onRef(kind === "pages" ? "fields" : "pages", id),
        )}
        {links(t("architecture.steps"), direct, onStep)}
        {indirect.length > 0 &&
          links(t("architecture.viaPage"), indirect, onStep)}
        {links(t("architecture.stories"), stories, onStory)}
        {links(t("architecture.flows"), flows, (id) => onEdit("flows", id))}
      </dl>
      {record.source && (
        <p>{t("architecture.sourceText", { source: record.source })}</p>
      )}
    </section>
  );
}
