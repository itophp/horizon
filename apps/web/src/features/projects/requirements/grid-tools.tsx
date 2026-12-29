import { useTranslation } from "react-i18next";
import {
  Check,
  Columns3,
  Filter,
  Grid2X2,
  ListTree,
  Plus,
  Redo2,
  Undo2,
  X,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
import type { GridProps } from "./model";
import { columns, type Column, type PastePreview } from "./grid-data";

type Tools = Pick<
  GridProps,
  | "onInsert"
  | "onFilter"
  | "onUndo"
  | "onRedo"
  | "readOnly"
  | "canUndo"
  | "canRedo"
> & {
  matrix: boolean;
  setMatrix: (show: boolean) => void;
  visible: Column[];
  toggle: (key: Column) => void;
};

export function GridTools({
  matrix,
  setMatrix,
  visible,
  toggle,
  onFilter,
  onInsert,
  readOnly,
  onUndo,
  onRedo,
  canUndo,
  canRedo,
}: Tools) {
  const { t } = useTranslation();
  const undo = t("projects:grid.undo"),
    redo = t("projects:grid.redo"),
    cols = t("projects:grid.columns");
  return (
    <div className="rqg-tools">
      <div className="inline-flex gap-0.5 rounded-lg bg-muted p-0.5">
        <Button
          variant={!matrix ? "outline" : "ghost"}
          aria-pressed={!matrix}
          size="xs"
          onClick={() => setMatrix(false)}
        >
          <ListTree />
          {t("projects:grid.steps")}
        </Button>
        <Button
          variant={matrix ? "outline" : "ghost"}
          aria-pressed={matrix}
          size="xs"
          onClick={() => setMatrix(true)}
        >
          <Grid2X2 />
          {t("projects:grid.matrix")}
        </Button>
      </div>
      <div className="flex flex-wrap items-center gap-1">
        {!readOnly && (
          <>
            <Button
              variant="ghost"
              size="icon-xs"
              title={undo}
              aria-label={undo}
              onClick={onUndo}
              disabled={!canUndo}
            >
              <Undo2 />
            </Button>
            <Button
              variant="ghost"
              size="icon-xs"
              title={redo}
              aria-label={redo}
              onClick={onRedo}
              disabled={!canRedo}
            >
              <Redo2 />
            </Button>
          </>
        )}
        <Button variant="ghost" size="xs" onClick={onFilter}>
          <Filter />
          {t("projects:grid.filter")}
        </Button>
        {!matrix && (
          <Popover>
            <PopoverTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label={cols}
                  title={cols}
                />
              }
            >
              <Columns3 />
            </PopoverTrigger>
            <PopoverContent
              className="w-44 gap-3 p-4"
              align="end"
              aria-label={cols}
            >
              {columns.slice(2).map((key) => (
                <label key={key} className="flex items-center gap-3">
                  <Checkbox
                    checked={visible.includes(key)}
                    onCheckedChange={() => toggle(key)}
                  />
                  {t("projects:grid." + key)}
                </label>
              ))}
            </PopoverContent>
          </Popover>
        )}
        {!readOnly && !matrix && (
          <Button variant="outline" size="xs" onClick={onInsert}>
            <Plus />
            {t("projects:grid.insert")}
          </Button>
        )}
      </div>
    </div>
  );
}

type PreviewProps = Pick<GridProps, "doc" | "readOnly" | "onChange"> & {
  preview: PastePreview;
  close: () => void;
};

export function PasteDialog({
  preview,
  close,
  doc,
  readOnly,
  onChange,
}: PreviewProps) {
  const { t } = useTranslation();
  const stale = doc !== preview.original;
  const message = readOnly
    ? t("projects:grid.readOnly")
    : stale
      ? t("projects:grid.changed")
      : preview.error;
  const next = !message && preview.next;
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogContent className="sm:max-w-3xl">
        <DialogTitle>{t("projects:grid.paste")}</DialogTitle>
        <DialogDescription>{t("projects:grid.preview")}</DialogDescription>
        {message && (
          <p role="alert" className="text-destructive">
            {message}
          </p>
        )}
        {preview.cells.length > 0 && (
          <div className="min-w-0 max-h-[55vh] overflow-auto">
            <Table className="table-fixed [&_td]:align-top [&_td]:whitespace-pre-wrap [&_td]:break-words">
              <TableHeader>
                <TableRow>
                  <TableHead>{t("projects:grid.position")}</TableHead>
                  <TableHead>{t("projects:grid.old")}</TableHead>
                  <TableHead>{t("projects:grid.new")}</TableHead>
                  {!preview.next && (
                    <TableHead>{t("projects:grid.issue")}</TableHead>
                  )}
                </TableRow>
              </TableHeader>
              <TableBody>
                {preview.cells.map(({ position, before, after, error }, i) => (
                  <TableRow key={i}>
                    <TableCell>{position}</TableCell>
                    <TableCell>
                      {before || t("projects:grid.emptyValue")}
                    </TableCell>
                    <TableCell>
                      {after || t("projects:grid.emptyValue")}
                    </TableCell>
                    {!preview.next && (
                      <TableCell className="text-destructive">
                        {error}
                      </TableCell>
                    )}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={close}>
            <X />
            {t("projects:grid.cancel")}
          </Button>
          {next && (
            <Button
              type="button"
              onClick={() => {
                onChange(next);
                close();
              }}
            >
              <Check />
              {t("projects:grid.confirmPaste")}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
