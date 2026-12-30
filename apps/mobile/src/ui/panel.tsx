import { useRef, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { SheetClose, SheetContent, SheetTitle } from "@/components/ui/sheet";

type PanelProps = {
  title: ReactNode;
  children: ReactNode;
  size: "picker" | "list" | "full";
  className?: string;
  action?: ReactNode;
  showCancel?: boolean;
};

// Mount inside a Sheet so the opener owns the selection, focus return and
// dismissal. Searches and lists remain inside one modal focus boundary.
export function MobilePanel({
  title,
  children,
  size,
  className = "",
  action,
  showCancel = true,
}: PanelProps) {
  const { t } = useTranslation();
  const header = useRef<HTMLDivElement>(null);
  return (
    <SheetContent
      side="bottom"
      showCloseButton={false}
      className={`mobile-panel ${className}`}
      data-size={size}
      initialFocus={showCancel ? undefined : header}
    >
      <div className="mobile-panel-header" ref={header} tabIndex={-1}>
        {showCancel && (
          <SheetClose render={<Button type="button" variant="ghost" />}>
            {t("common:actions.cancel")}
          </SheetClose>
        )}
        <SheetTitle>{title}</SheetTitle>
        {action}
      </div>
      {children}
    </SheetContent>
  );
}
