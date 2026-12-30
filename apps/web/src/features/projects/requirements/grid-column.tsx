import { useRef } from "react";
import { BookOpen, SquareArrowOutUpRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { widths, type Column, type GridIndex } from "./grid-data";
import type { GridProps, Step } from "./model";

export function ColumnGrip({
  column,
  size,
  onResize,
}: {
  column: Column;
  size: number;
  onResize: (value: number) => void;
}) {
  const { t } = useTranslation();
  const start = useRef<number | null>(null);
  const min = column === "name" ? 115 : 78;
  const max = column === "name" ? 280 : 760;
  const set = (n: number) => onResize(Math.max(min, Math.min(n, max)));
  return (
    <span
      className="rqg-grip"
      tabIndex={0}
      role="separator"
      aria-orientation="vertical"
      aria-valuenow={size}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-label={t("projects:grid.resize", {
        column: t("projects:grid." + column),
      })}
      onDoubleClick={() => onResize(widths[column])}
      onPointerDown={(e) => {
        start.current = e.clientX - size;
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        if (start.current !== null) set(e.clientX - start.current);
      }}
      onLostPointerCapture={() => {
        start.current = null;
      }}
      onKeyDown={(e) => {
        if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
          e.preventDefault();
          e.stopPropagation();
          set(size + (e.key === "ArrowLeft" ? -12 : 12));
        }
      }}
    />
  );
}

export function CellLinks({
  step,
  column: key,
  db,
  onRef,
  onStory,
}: Pick<GridProps, "onRef" | "onStory"> & {
  db: GridIndex;
  step: Step;
  column: "storyIds" | "pageIds" | "fieldIds";
}) {
  return step[key].map((id) => {
    const item = db[key].get(id);
    if (!item) return null;
    return (
      <Button
        key={id}
        tabIndex={-1}
        variant="link"
        size="xs"
        className="rqg-link"
        title={item.name}
        onClick={(e) => {
          if (e.shiftKey) return;
          e.stopPropagation();
          if (key === "storyIds") onStory(id);
          else onRef(key === "pageIds" ? "pages" : "fields", id);
        }}
      >
        {key === "storyIds" ? <BookOpen /> : <SquareArrowOutUpRight />}
        <span className="truncate">
          {key === "storyIds" ? item.id : item.name}
        </span>
      </Button>
    );
  });
}
