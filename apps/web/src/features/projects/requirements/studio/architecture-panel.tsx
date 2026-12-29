import { Card } from "@/components/ui/card";
import {
  Table,
  TableHeader,
  TableRow,
  TableHead,
  TableBody,
  TableCell,
} from "@/components/ui/table";
import { Fragment, useRef, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  ChevronsUp,
  Database,
  List,
  Plus,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import type { Step } from "../model";
import { InlineCell, QuickRow, type PanelProps } from "./architecture-cells";
import { Pages } from "./architecture-pages";
import { HeightDivider } from "./height-divider";
import { RowTools } from "./architecture-tools";
import { useStudio } from "./i18n";
import "./architecture-panel.css";

function Objects(props: PanelProps & { step?: Step }) {
  const { doc, flow, readOnly, step } = props;
  const t = useStudio();
  const section = useRef<HTMLElement>(null);
  const [all, setAll] = useState(false);
  const [expanded, setExpanded] = useState("");
  const rows = all
    ? doc.objects
    : doc.objects.filter((row) => flow.objectIds?.includes(row.id));
  const selected = rows.find((row) => row.id === expanded);
  function expand(id: string, focus = false) {
    setExpanded(id);
    requestAnimationFrame(() => {
      const panel = section.current;
      if (!panel) return;
      const grid = panel.querySelector(".oa-arch-grid")!;
      const row = grid.querySelector<HTMLTableRowElement>(
        "tr[data-expanded=true]",
      );
      if (row)
        grid.scrollTop =
          row.offsetTop - (grid.querySelector("thead")?.clientHeight ?? 0);
      else grid.scrollTop = 0;
      if (focus)
        panel
          .querySelector<HTMLInputElement>("[data-arch-quick]")
          ?.focus({ preventScroll: true });
    });
  }
  return (
    <Card
      size="sm"
      variant="flush"
      render={<section ref={section} />}
      className="oa-arch-objects"
    >
      <header>
        <Database aria-hidden="true" />
        <h3>{t("archObjects")}</h3>
        <small>
          {t(all ? "archCountAll" : "archCountObjects", { total: rows.length })}
        </small>
        {selected && (
          <>
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={() => expand("")}
            >
              <ChevronsUp />
              {t("archCollapse")}
            </Button>
            {!readOnly && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                onClick={() => expand("", true)}
              >
                <Plus />
                {t("archNewObject")}
              </Button>
            )}
          </>
        )}
        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={() => {
            expand("");
            setAll(!all);
          }}
        >
          <List />
          {t(all ? "archBack" : "archListObjects")}
        </Button>
      </header>
      <div className="oa-arch-grid">
        <Table aria-label={t("archObjects")}>
          <TableHeader>
            <TableRow>
              <TableHead>{t("archObjectName")}</TableHead>
              <TableHead>{t("archObjectRule")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => {
              const fields = doc.fields.filter((f) => f.objectId === row.id);
              const open = row.id === expanded;
              const sample = fields
                .slice(0, 4)
                .map((f) => f.name)
                .join(t("archSeparator"));
              return (
                <Fragment key={row.id}>
                  <TableRow
                    data-expanded={open}
                    data-related={step?.objectIds?.includes(row.id)}
                  >
                    <TableCell>
                      <div className="oa-arch-content">
                        <Button
                          size="icon-xs"
                          variant="ghost"
                          type="button"
                          aria-label={t("archExpand", { name: row.name })}
                          aria-expanded={open}
                          onClick={() => expand(open ? "" : row.id)}
                        >
                          {open ? <ChevronDown /> : <ChevronRight />}
                        </Button>
                        <InlineCell {...props} kind="objects" row={row} />
                        <small>{fields.length}</small>
                        {!readOnly && (
                          <Button
                            size="icon-xs"
                            variant="ghost"
                            type="button"
                            aria-label={t("archAddField", { name: row.name })}
                            title={t("archAddField", { name: row.name })}
                            onClick={() => expand(row.id, true)}
                          >
                            <Plus />
                          </Button>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="oa-arch-content">
                        <div className="oa-arch-summary">
                          <InlineCell
                            {...props}
                            kind="objects"
                            row={row}
                            description
                          />
                          {!open && fields.length > 0 && (
                            <Button
                              type="button"
                              size="xs"
                              variant="ghost"
                              onClick={() => expand(row.id)}
                            >
                              {fields.length > 4
                                ? t("archSummary", {
                                    sample,
                                    total: fields.length,
                                  })
                                : sample}
                            </Button>
                          )}
                        </div>
                        {!readOnly && (
                          <RowTools
                            {...props}
                            kind="objects"
                            row={row}
                            all={all}
                          />
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                  {open &&
                    fields.map((field) => (
                      <TableRow
                        key={field.id}
                        data-arch-field=""
                        data-related={step?.fieldIds.includes(field.id)}
                      >
                        <TableCell>
                          <div className="oa-arch-content">
                            <InlineCell {...props} kind="fields" row={field} />
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="oa-arch-content">
                            <InlineCell
                              {...props}
                              kind="fields"
                              row={field}
                              description
                            />
                            {!readOnly && (
                              <RowTools
                                {...props}
                                kind="fields"
                                row={field}
                                all={all}
                              />
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                </Fragment>
              );
            })}
          </TableBody>
        </Table>
        {!rows.length && (
          <p>{t(readOnly ? "archBlank" : "archEmptyObjects")}</p>
        )}
      </div>
      {!readOnly && (
        <QuickRow
          {...props}
          kind={selected ? "fields" : "objects"}
          objectId={selected?.id}
        />
      )}
    </Card>
  );
}

const initialPageHeight = 56;

export function ArchitecturePanel(props: PanelProps & { step?: Step }) {
  const t = useStudio();
  const [ratio, resize] = useState(initialPageHeight);
  return (
    <aside
      className="oa-architecture"
      key={props.flow.id}
      style={{ gridTemplateRows: `${ratio}% auto minmax(0, 1fr)` }}
    >
      <Pages {...props} />
      <HeightDivider
        label={t("archSplit")}
        value={ratio}
        initial={initialPageHeight}
        min={34}
        max={70}
        onChange={resize}
      />
      <Objects {...props} />
    </aside>
  );
}
