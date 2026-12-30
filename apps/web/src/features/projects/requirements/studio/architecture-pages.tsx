import { Card } from "@/components/ui/card";
import {
  Table,
  TableHeader,
  TableRow,
  TableHead,
  TableBody,
  TableCell,
} from "@/components/ui/table";
import { Fragment, useRef, useState, useLayoutEffect } from "react";
import {
  Check,
  ChevronRight,
  CornerDownRight,
  List,
  PanelsTopLeft,
  Pencil,
  Plus,
  X,
} from "lucide-react";
import { useForm, useWatch } from "react-hook-form";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { ChoiceSelect } from "@/components/shared/choice-select";
import type { Page, Step } from "../model";
import { directoryLoop, updateRow } from "../state";
import { pageTree, savePage } from "./architecture-actions";
import { InlineCell, QuickRow, type PanelProps } from "./architecture-cells";
import { RowTools } from "./architecture-tools";
import { useStudio } from "./i18n";

type Line = { target: Page; edit: boolean };
function PageEditor({
  doc,
  flow,
  onChange,
  line,
  close,
}: PanelProps & { line: Line; close: () => void }) {
  const t = useStudio();
  const item = line.edit ? line.target : undefined;
  const form = useForm({
    defaultValues: {
      name: item?.name ?? "",
      description: item?.rule ?? "",
      kind: item && item.kind !== "button" ? "page" : "button",
      parentId: item?.parentId ?? line.target.id,
    },
  });
  const [kind, parentId] = useWatch({
    control: form.control,
    name: ["kind", "parentId"],
  });
  const [error, setError] = useState<
    "archEmptyName" | "archLoop" | "archHasChildren"
  >();
  const save = form.handleSubmit((values) => {
    if (!values.name.trim()) return setError("archEmptyName");
    if (item && directoryLoop(doc, item.id, values.parentId))
      return setError("archLoop");
    if (
      values.kind === "button" &&
      item &&
      doc.pages.some((p) => p.parentId === item.id)
    )
      return setError("archHasChildren");
    onChange(
      savePage(doc, flow, item, {
        name: values.name.trim(),
        description: values.description.trim(),
        button: values.kind === "button",
        parentId: values.parentId,
      }),
    );
    close();
  });
  const parents = doc.pages.filter(
    (p) =>
      p.id !== item?.id &&
      p.kind !== "button" &&
      (p.appId === line.target.appId || p.id === item?.parentId),
  );
  return (
    <TableRow
      className="oa-arch-editor"
      onKeyDown={(event) => {
        if (
          event.nativeEvent.isComposing ||
          !(
            event.target instanceof HTMLElement &&
            event.target.matches("input,textarea")
          )
        )
          return;
        if (event.key === "Escape") {
          event.preventDefault();
          close();
        }
        if (event.key === "Enter" && !event.shiftKey) {
          event.preventDefault();
          void save();
        }
      }}
    >
      <TableCell>
        <Input
          autoFocus
          aria-label={t("archChildName")}
          placeholder={t("archNamePlaceholder")}
          {...form.register("name")}
        />
        <ChoiceSelect
          size="sm"
          aria-label={t("archKind")}
          value={kind}
          onChange={(id) => form.setValue("kind", id)}
          options={[
            { value: "page", label: t("archKindPage") },
            { value: "button", label: t("archKindButton") },
          ]}
        />
        <ChoiceSelect
          size="sm"
          aria-label={t("archParent")}
          value={parentId}
          onChange={(id) => form.setValue("parentId", id)}
          options={[
            { value: "", label: t("archRoot") },
            ...parents.map((p) => ({ value: p.id, label: p.name })),
          ]}
        />
      </TableCell>
      <TableCell>
        <Textarea
          rows={3}
          aria-label={t("archDescription")}
          placeholder={t("archMarkdown")}
          {...form.register("description")}
        />
        {error && <small role="alert">{t(error)}</small>}
        <div className="oa-arch-actions">
          <Button size="xs" variant="ghost" type="button" onClick={close}>
            <X />
            {t("archCancel")}
          </Button>
          <Button size="xs" type="button" onClick={() => void save()}>
            <Check />
            {t(item ? "confirm" : "archAdd")}
          </Button>
        </div>
      </TableCell>
    </TableRow>
  );
}

export function Pages(props: PanelProps & { step?: Step }) {
  const { doc, flow, step, readOnly, onChange } = props;
  const t = useStudio();
  const [all, setAll] = useState(false);
  const [line, setLine] = useState<Line>();
  const grid = useRef<HTMLDivElement>(null);
  const currentId = step?.pageIds[0];
  const stepId = step?.id;
  const bound = doc.pages.filter((p) => flow.pageIds?.includes(p.id));
  const rows = pageTree(
    all
      ? doc.pages.filter(
          (p) => p.appId === flow.appId || flow.pageIds?.includes(p.id),
        )
      : bound,
  );
  useLayoutEffect(() => {
    if (currentId)
      grid.current
        ?.querySelector("tr[data-related=true]")
        ?.scrollIntoView?.({ block: "nearest" });
    else if (grid.current && !stepId) grid.current.scrollTop = 0;
  }, [currentId, stepId, all]);
  return (
    <>
      <Card
        size="sm"
        variant="flush"
        render={<section />}
        className="oa-arch-pages"
      >
        <header>
          <PanelsTopLeft aria-hidden="true" />
          <h3>{t("archPages")}</h3>
          <small>
            {t(all ? "archCountModule" : "archCountPages", {
              total: rows.length,
            })}
          </small>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => {
              setLine(undefined);
              setAll(!all);
            }}
          >
            <List />
            {t(all ? "archBack" : "archListPages")}
          </Button>
        </header>
        <div className="oa-arch-context">
          {step ? (
            <>
              <strong title={step.name}>{step.name}</strong>
              <ChevronRight aria-hidden="true" />
              <span>{t("archPage")}</span>
              <ChoiceSelect
                size="sm"
                aria-label={t("archChoose", { name: step.name })}
                value={step.pageIds.length > 1 ? null : (currentId ?? "")}
                placeholder={step.pageIds
                  .map((id) => doc.pages.find((page) => page.id === id)?.name)
                  .join(t("archSeparator"))}
                disabled={readOnly}
                onChange={(id) =>
                  onChange(
                    updateRow(doc, "steps", {
                      ...step,
                      pageIds: id ? [id] : [],
                    }),
                  )
                }
                options={[
                  { value: "", label: t("archNone") },
                  ...bound
                    .filter((p) => p.kind !== "button")
                    .map((p) => ({ value: p.id, label: p.name })),
                ]}
              />
            </>
          ) : (
            t("archPick")
          )}
        </div>

        <div className="oa-arch-grid" ref={grid}>
          <Table aria-label={t("archPages")}>
            <TableHeader>
              <TableRow>
                <TableHead>{t("archPageName")}</TableHead>
                <TableHead>{t("archPageRule")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map(({ page, depth }) => {
                const action = page.kind === "button";
                return (
                  <Fragment key={page.id}>
                    <TableRow data-related={step?.pageIds.includes(page.id)}>
                      <TableCell>
                        <div className="oa-arch-content">
                          {depth > 0 && (
                            <span
                              className="oa-arch-indent"
                              aria-hidden="true"
                              style={{
                                paddingLeft: Math.min(36, (depth - 1) * 13),
                              }}
                            >
                              <CornerDownRight size={12} />
                            </span>
                          )}
                          {action && (
                            <small className="oa-arch-badge">
                              {t("archOperation")}
                            </small>
                          )}
                          <InlineCell {...props} kind="pages" row={page} />
                          {!action && !readOnly && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-xs"
                              aria-label={t("archChild", { name: page.name })}
                              title={t("archChild", { name: page.name })}
                              onClick={() =>
                                setLine({ target: page, edit: false })
                              }
                            >
                              <Plus />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="oa-arch-content">
                          <InlineCell
                            {...props}
                            kind="pages"
                            row={page}
                            description
                          />
                          {!readOnly && (
                            <RowTools
                              {...props}
                              kind="pages"
                              row={page}
                              all={all}
                            >
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                aria-label={t("archEditPage", {
                                  name: page.name,
                                })}
                                title={t("archEditPage", { name: page.name })}
                                onClick={() =>
                                  setLine({ target: page, edit: true })
                                }
                              >
                                <Pencil />
                              </Button>
                            </RowTools>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                    {!readOnly && line?.target.id === page.id && (
                      <PageEditor
                        key={String(line.edit)}
                        {...props}
                        line={{ ...line, target: page }}
                        close={() => setLine(undefined)}
                      />
                    )}
                  </Fragment>
                );
              })}
            </TableBody>
          </Table>
          {!rows.length && (
            <p>{t(readOnly ? "archBlank" : "archEmptyPages")}</p>
          )}
        </div>
        {!readOnly && <QuickRow {...props} kind="pages" />}
      </Card>
    </>
  );
}
