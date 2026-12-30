import type { ReactNode } from "react";
import { Check } from "lucide-react";
import { Button } from "@/components/ui/button";

export function MobileOption({
  children,
  selected,
  disabled,
  onClick,
  multiple = false,
}: {
  children: ReactNode;
  selected: boolean;
  disabled?: boolean;
  onClick: () => void;
  multiple?: boolean;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      className="mobile-option"
      aria-pressed={selected}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
      <span
        className="mobile-option-mark"
        data-multiple={multiple || undefined}
        aria-hidden
      >
        {selected && <Check />}
      </span>
    </Button>
  );
}
