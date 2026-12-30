import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";

export function MobileList({
  children,
  inset = false,
}: {
  children: ReactNode;
  inset?: boolean;
}) {
  return (
    <div className={inset ? "mobile-inset" : "mobile-list"}>{children}</div>
  );
}

// Wrap one labelable control so the icon and name are also touch targets.
export function MobileCell({
  icon: Icon,
  label,
  children,
}: {
  icon: LucideIcon;
  label: string;
  children: ReactNode;
}) {
  return (
    <label className="mobile-cell">
      <Icon aria-hidden />
      <span>{label}</span>
      {children}
    </label>
  );
}
