import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { BookOpen, Check, Plus, X } from "lucide-react";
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
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
import type {
  Flow,
  GridProps,
  Step,
  Story,
  RequirementDocument,
} from "./model";
import type { grouped } from "./grid-data";

type Intersection = {
  story: Story;
  flow: Flow;
  rows: Step[];
  original: RequirementDocument;
};

export function StoryMatrix({
  doc,
  groups,
  onStory,
  readOnly,
  onChange,
}: Pick<GridProps, "doc" | "onStory" | "readOnly" | "onChange"> & {
  groups: ReturnType<typeof grouped>;
}) {
  const { t } = useTranslation();
  const [edit, setEdit] = useState<Intersection>();
  const [linked, setLinked] = useState<string[]>([]);
  // Each cell holds the visible step IDs only. Never replace a whole flow's links on a filtered view.
  const coverage = useMemo(
    () =>
      groups.map(({ rows }) => {
        const byStory = new Map<string, string[]>();
        for (const row of rows)
          for (const id of row.storyIds) {
            const list = byStory.get(id);
            if (list) list.push(row.id);
            else byStory.set(id, [row.id]);
          }
        return byStory;
      }),
    [groups],
  );
  const stale = edit && edit.original !== doc;
  const title = (s: Story, f: Flow) =>
    t("projects:grid.matrixCell", { story: s.name, flow: f.name });
  function apply() {
    if (!edit || stale || readOnly) return;
    const visible = new Set(edit.rows.map((r) => r.id));
    const ids = new Set(linked);
    const story = edit.story.id;
    const steps = doc.steps.map((r) => {
      if (!visible.has(r.id) || r.storyIds.includes(story) === ids.has(r.id))
        return r;
      return {
        ...r,
        storyIds: ids.has(r.id)
          ? [...r.storyIds, story]
          : r.storyIds.filter((id) => id !== story),
      };
    });
    if (steps.some((r, i) => r !== doc.steps[i])) onChange({ ...doc, steps });
    setEdit(undefined);
  }
  if (!doc.stories.length)
    return <p className="rqg-empty">{t("projects:grid.noStory")}</p>;
  return (
    <>
      <Table
        className="rqg-matrix"
        aria-label={t("projects:grid.matrix")}
        style={{ minWidth: 225 + groups.length * 144 }}
      >
        <TableHeader>
          <TableRow>
            <TableHead>{t("projects:grid.story")}</TableHead>
            {groups.map(({ flow }) => (
              <TableHead key={flow.id}>
                {t("projects:grid.choice", { id: flow.id, name: flow.name })}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {doc.stories.map((story) => (
            <TableRow key={story.id}>
              <TableCell>
                <Button
                  variant="link"
                  size="sm"
                  className="max-w-full"
                  onClick={() => onStory(story.id)}
                >
                  <BookOpen />
                  <span className="truncate">
                    {t("projects:grid.choice", {
                      id: story.id,
                      name: story.name,
                    })}
                  </span>
                </Button>
              </TableCell>
              {groups.map(({ flow, rows }, i) => {
                const linkedIds = coverage[i].get(story.id) ?? [];
                return (
                  <TableCell key={flow.id}>
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={title(story, flow)}
                      className="h-auto min-h-8 w-full justify-start"
                      data-linked={linkedIds.length > 0}
                      onClick={() => {
                        setLinked(linkedIds);
                        setEdit({ flow, rows, story, original: doc });
                      }}
                    >
                      {linkedIds.length ? (
                        <>
                          <Check />
                          <span className="whitespace-normal text-left">
                            {linkedIds.join("、")}
                          </span>
                        </>
                      ) : readOnly ? (
                        t("projects:grid.empty")
                      ) : (
                        <Plus />
                      )}
                    </Button>
                  </TableCell>
                );
              })}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {edit && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setEdit(undefined);
          }}
        >
          <DialogContent>
            <DialogTitle className="pr-6">
              {title(edit.story, edit.flow)}
            </DialogTitle>
            <DialogDescription>
              {t(
                readOnly
                  ? "projects:grid.readOnly"
                  : "projects:grid.mappingHint",
              )}
            </DialogDescription>
            {stale && (
              <p role="alert" className="text-destructive">
                {t("projects:grid.changed")}
              </p>
            )}
            <div className="grid max-h-[50vh] gap-3 overflow-auto p-1">
              {edit.rows.map((r) => (
                <label key={r.id} className="flex items-center gap-3">
                  <Checkbox
                    checked={linked.includes(r.id)}
                    disabled={readOnly || stale}
                    onCheckedChange={(checked) =>
                      setLinked((list) =>
                        checked
                          ? [...list, r.id]
                          : list.filter((id) => id !== r.id),
                      )
                    }
                  />
                  {t("projects:grid.choice", { id: r.id, name: r.name })}
                </label>
              ))}
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setEdit(undefined)}>
                <X />
                {t(readOnly ? "admin:actions.close" : "projects:grid.cancel")}
              </Button>
              {!readOnly && (
                <Button onClick={apply} disabled={stale}>
                  <Check />
                  {t("projects:grid.apply")}
                </Button>
              )}
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}
