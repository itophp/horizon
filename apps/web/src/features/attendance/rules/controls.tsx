import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Info } from "lucide-react";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";

export function RuleRow({
  label,
  required,
  hint,
  help,
  children,
}: {
  label: ReactNode;
  required?: boolean;
  hint?: ReactNode;
  help?: string;
  children: ReactNode;
}) {
  const { t } = useTranslation("attendanceEditor");
  return (
    <div
      className="cr-row"
      role="group"
      aria-label={typeof label === "string" ? label : undefined}
    >
      <div className="cr-label">
        {required && (
          <span className="cr-required" aria-hidden="true">
            {t("required")}
          </span>
        )}
        {label}
        {help && (
          <Tooltip>
            <TooltipTrigger className="cr-info" aria-label={help}>
              <Info aria-hidden size={12} />
            </TooltipTrigger>
            <TooltipContent className="max-w-72">{help}</TooltipContent>
          </Tooltip>
        )}
      </div>
      <div className="cr-field">
        {children}
        {hint && <div className="cr-hint">{hint}</div>}
      </div>
    </div>
  );
}

type DialogProps = {
  title: ReactNode;
  open: boolean;
  onClose: () => void;
  onSave: () => void;
  children: ReactNode;
  width?: number;
  extra?: ReactNode;
  error?: string;
  readOnly?: boolean;
  saveLabel?: string;
  disabled?: boolean;
};
export function RuleDialog({
  title,
  open,
  onClose,
  onSave,
  width = 760,
  extra,
  error,
  children,
  readOnly,
  saveLabel,
  disabled,
}: DialogProps) {
  const { t } = useTranslation("attendanceEditor");
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent
        className="cr-dialog"
        style={{ width }}
        aria-describedby={undefined}
      >
        <DialogTitle>{title}</DialogTitle>
        <div className="cr-dialog-body">{children}</div>
        <div>
          {error && (
            <div className="cr-error" role="alert">
              {error}
            </div>
          )}
          <div className="cr-dialog-actions">
            {extra && <div className="cr-extra">{extra}</div>}
            {!readOnly && (
              <Button
                type="button"
                className="cr-primary"
                disabled={disabled}
                onClick={onSave}
              >
                {saveLabel ?? t("save")}
              </Button>
            )}
            <Button type="button" variant="secondary" onClick={onClose}>
              {readOnly ? t("close") : t("cancel")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
