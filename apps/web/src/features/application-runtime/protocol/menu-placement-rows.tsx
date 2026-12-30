import { useRef } from "react";
import { useTranslation } from "react-i18next";
import {
  ArrowDown,
  ArrowUp,
  FolderPlus,
  GripVertical,
  Layers,
  Pencil,
} from "lucide-react";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import {
  groupKey,
  moveMenu,
  type MenuRow,
  type PlacementEdit,
} from "./menu-placement-model";

export function MenuPlacementRows({
  rows,
  writable,
  disabled,
  setEdit,
  preview,
}: {
  rows: MenuRow[];
  writable: boolean;
  disabled: boolean;
  setEdit: (edit: PlacementEdit) => void;
  preview: (rows: MenuRow[]) => void;
}) {
  const { t, i18n } = useTranslation("governance");
  const lang = i18n.language.startsWith("zh") ? "zhCN" : "en";
  const dragging = useRef<string | null>(null);
  const groups = new Map<string, MenuRow[]>();
  for (const row of rows) {
    const key = groupKey(row.position);
    const members = groups.get(key);
    if (members) members.push(row);
    else groups.set(key, [row]);
  }
  const options = Array.from(groups, ([value, [{ position: p }]]) => ({
    value,
    label: t("placement.path", {
      domain: p.domainLabel[lang] || t(p.domainLabel.key),
      group: p.groupLabel[lang] || t(p.groupLabel.key),
    }),
  }));
  return (
    <>
      {options.map(({ value: key, label }) => {
        const members = groups.get(key)!;
        const p = members[0].position;
        return (
          <section key={key} className="grid gap-1 rounded-lg border">
            <div className="flex flex-wrap items-center justify-between gap-1 bg-muted/40 px-3 py-2">
              <h3 className="text-sm font-medium">{label}</h3>
              {writable && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={disabled}
                  onClick={() => setEdit({ kind: "edit", row: members[0] })}
                >
                  <Pencil />
                  {t("placement.edit")}
                </Button>
              )}
            </div>
            <ol className="divide-y">
              {members.map((row, index) => {
                const title = row.label?.[lang] || t(row.labelKey);
                const move = (delta: number) =>
                  preview(moveMenu(rows, row.key, p, index + delta));
                return (
                  <li
                    key={row.key}
                    className="flex flex-wrap items-center gap-2 px-3 py-2"
                    draggable={!disabled}
                    onDragStart={(e) => {
                      dragging.current = row.key;
                      e.dataTransfer.effectAllowed = "move";
                      e.dataTransfer.setData("application/x-menu-key", row.key);
                    }}
                    onDragOver={(e) => {
                      if (dragging.current) e.preventDefault();
                    }}
                    onDragEnd={() => {
                      dragging.current = null;
                    }}
                    onDrop={(e) => {
                      e.preventDefault();
                      if (dragging.current && dragging.current !== row.key)
                        preview(moveMenu(rows, dragging.current, p, index));
                      dragging.current = null;
                    }}
                  >
                    {writable && (
                      <GripVertical
                        className="size-4 cursor-grab text-muted-foreground"
                        aria-hidden
                      />
                    )}
                    <div className="min-w-32 grow basis-32">
                      <strong className="block text-sm font-medium">
                        {title}
                      </strong>
                      <span className="text-xs text-muted-foreground">
                        {row.applicationLabel?.[lang] ||
                          t(row.applicationLabelKey)}
                      </span>
                    </div>
                    {writable && (
                      <>
                        <ChoiceSelect
                          className="w-full sm:w-56"
                          aria-label={t("placement.destination", { title })}
                          options={options}
                          value={key}
                          disabled={disabled}
                          onChange={(value) => {
                            const dest = groups.get(value)?.[0]?.position;
                            if (dest && value !== key)
                              preview(moveMenu(rows, row.key, dest));
                          }}
                        />
                        <div className="flex gap-1">
                          <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            disabled={disabled || index === 0}
                            onClick={() => move(-1)}
                            aria-label={t("menusMoveUp")}
                          >
                            <ArrowUp />
                          </Button>
                          <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            disabled={disabled || index === members.length - 1}
                            onClick={() => move(1)}
                            aria-label={t("menusMoveDown")}
                          >
                            <ArrowDown />
                          </Button>
                          <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            disabled={disabled}
                            onClick={() => setEdit({ kind: "group", row })}
                            aria-label={t("placement.group")}
                            title={t("placement.group")}
                          >
                            <FolderPlus />
                          </Button>
                          <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            disabled={disabled}
                            onClick={() => setEdit({ kind: "domain", row })}
                            aria-label={t("placement.domain")}
                            title={t("placement.domain")}
                          >
                            <Layers />
                          </Button>
                        </div>
                      </>
                    )}
                  </li>
                );
              })}
            </ol>
          </section>
        );
      })}
    </>
  );
}
