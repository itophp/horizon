import { createContext, useContext, useEffect } from "react";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";

export const MenuActivationContext = createContext<(() => void) | null>(null);

// Only mount after a page's permission, definition and blocking data checks.
// A preserved tab can become active again without remounting its page.
export function MenuActivated() {
  const activate = useContext(MenuActivationContext);
  const active = useWorkspaceActive();
  useEffect(() => {
    if (active) activate?.();
  }, [active, activate]);
  return null;
}
