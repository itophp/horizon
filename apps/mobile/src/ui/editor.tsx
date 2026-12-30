import type { ComponentProps } from "react";
import type { EditorDialog as RuntimeEditor } from "@/components/shared/editor-dialog";
import { Sheet, SheetDescription } from "@/components/ui/sheet";
import { MobilePanel } from "./panel";

// Each caller already owns its actions, busy guard and cancellation policy.
export function MobileEditor({
  open,
  onOpenChange,
  title,
  description,
  children,
  size = "list",
}: ComponentProps<typeof RuntimeEditor> & { size?: "full" | "list" }) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <MobilePanel
        title={title}
        size={size}
        className="mobile-editor"
        showCancel={false}
      >
        <SheetDescription>{description}</SheetDescription>
        {children}
      </MobilePanel>
    </Sheet>
  );
}

export { MobileEditor as EditorDialog };
