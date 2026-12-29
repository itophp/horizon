import { useEffect, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Redo2, Undo2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useStudio } from "./i18n";

export interface DraftControls {
  undo: () => void;
  redo: () => void;
  canUndo: boolean;
  canRedo: boolean;
}
export function DraftHistory({
  undo,
  redo,
  canUndo,
  canRedo,
  readOnly,
  children,
}: DraftControls & { readOnly: boolean; children?: ReactNode }) {
  const { t: tr } = useTranslation();
  const t = useStudio();
  useEffect(() => {
    const keyboard = (e: KeyboardEvent) => {
      if (
        e.defaultPrevented ||
        e.isComposing ||
        document.querySelector('[role="dialog"]') ||
        (e.target instanceof Element &&
          e.target.closest("input,textarea,select,[contenteditable=true]"))
      )
        return;
      if (!(e.ctrlKey || e.metaKey)) return;
      const key = e.key.toLowerCase();
      if (key === "z" && !e.shiftKey && canUndo) {
        e.preventDefault();
        undo();
      }
      if ((key === "y" || (key === "z" && e.shiftKey)) && canRedo) {
        e.preventDefault();
        redo();
      }
    };
    document.addEventListener("keydown", keyboard);
    return () => document.removeEventListener("keydown", keyboard);
  }, [undo, redo, canUndo, canRedo]);

  return readOnly ? (
    <small>{t("readOnly")}</small>
  ) : (
    <div className="oa-history">
      {" "}
      <Button
        variant="ghost"
        size="sm"
        type="button"
        className="oa-action"
        aria-label={tr("projects:req.undo")}
        disabled={!canUndo}
        onClick={undo}
      >
        <Undo2 />
      </Button>
      <Button
        variant="ghost"
        size="sm"
        type="button"
        className="oa-action"
        aria-label={tr("projects:req.redo")}
        disabled={!canRedo}
        onClick={redo}
      >
        <Redo2 />
      </Button>
      {children}
    </div>
  );
}
