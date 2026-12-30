import { useTranslation } from "react-i18next";
import { Expand, Link2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { GridProps } from "./model";
import { useStepGrid } from "./grid-controller";
import { GridTools, PasteDialog } from "./grid-tools";
import { StoryMatrix } from "./grid-matrix";
import { StepsTable } from "./grid-table";
import "./grid.css";

export function RequirementGrid(props: GridProps) {
  const { doc, steps, readOnly, onEdit } = props;
  const { t } = useTranslation();
  const {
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
    toggleColumn,
    toggleGroup,
  } = useStepGrid(props);
  const editor =
    edit &&
    !edit.formula &&
    (edit.key === "appId" ? (
      <Select
        open
        value={edit.value}
        onValueChange={(v) => {
          if (v !== null) commit(v);
        }}
        onOpenChange={(open) => {
          if (!open) setEditing(undefined);
        }}
      >
        <SelectTrigger aria-label={t("projects:grid.editApp")}>
          <SelectValue>{db.appId.get(edit.value)?.name}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {doc.apps.map((app) => (
            <SelectItem key={app.id} value={app.id}>
              {doc.apps.some(
                (other) => other.id !== app.id && other.name === app.name,
              )
                ? t("projects:grid.choice", {
                    id: app.id,
                    name: [app.group, app.name].filter(Boolean).join(" / "),
                  })
                : app.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    ) : (
      <Input
        autoFocus
        className="rqg-inline"
        aria-label={t("projects:grid." + edit.key)}
        value={edit.value}
        onFocus={(e) => {
          if (edit.value === edit.step[edit.key]) e.target.select();
        }}
        onChange={(e) => setEditing({ ...edit, value: e.target.value })}
        onKeyDown={editorKey}
        onBlur={() => commit()}
      />
    ));
  const stories = new Set(steps.flatMap((step) => step.storyIds));
  return (
    <section className="rqg">
      <GridTools
        {...props}
        matrix={matrix}
        setMatrix={setMatrix}
        visible={keys}
        toggle={toggleColumn}
      />
      {!matrix && (
        <div className="rqg-formula">
          <span className="rqg-address">{active?.id}</span>
          <Input
            aria-label={t("projects:grid.value")}
            value={edit?.value ?? value.replaceAll("\n", " ")}
            readOnly={!canWrite}
            onChange={(e) => {
              if (active && canWrite && (key === "name" || key === "role"))
                setEditing({
                  step: active,
                  key,
                  value: e.target.value,
                  formula: true,
                });
            }}
            onKeyDown={editorKey}
            onBlur={() => commit()}
          />
          <Button
            size="icon-xs"
            variant="ghost"
            disabled={!active}
            title={t("projects:grid.editLinks")}
            aria-label={t("projects:grid.editLinks")}
            onClick={() => onEdit(active.id, "links")}
          >
            <Link2 />
          </Button>
          <Button
            size="icon-xs"
            variant="ghost"
            disabled={!active}
            title={t("projects:grid.details")}
            aria-label={t("projects:grid.details")}
            onClick={() => onEdit(active.id)}
          >
            <Expand />
          </Button>
        </div>
      )}
      {!groups.length ? (
        <p className="rqg-empty">{t("projects:grid.none")}</p>
      ) : matrix ? (
        <StoryMatrix {...props} groups={groups} />
      ) : (
        <StepsTable
          {...props}
          groups={groups}
          hidden={hidden}
          keys={keys}
          db={db}
          area={area}
          activeId={active?.id}
          activeColumn={key}
          onCell={select}
          open={begin}
          toggleGroup={toggleGroup}
          tableRef={table}
          onCopy={copy}
          onPaste={paste}
          onKeyDown={keyDown}
          editor={editor}
        />
      )}
      <footer className="rqg-meta">
        <span>
          {t("projects:grid.summary", {
            flows: groups.length,
            steps: steps.length,
            stories: stories.size,
          })}
        </span>
        {notice ? (
          <span role="alert" className="text-destructive">
            {notice}
          </span>
        ) : (
          <span>
            {t(
              readOnly
                ? "projects:grid.readOnly"
                : matrix
                  ? "projects:grid.matrixHelp"
                  : "projects:grid.hint",
            )}
          </span>
        )}
      </footer>
      {preview && (
        <PasteDialog
          {...props}
          preview={preview}
          close={() => {
            setPreview(undefined);
            reset();
          }}
        />
      )}
    </section>
  );
}
