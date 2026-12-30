import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { Search, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

export function MobileSearch({
  label,
  value,
  onChange,
  onComposingChange,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  onComposingChange?: (composing: boolean) => void;
}) {
  const { t } = useTranslation("admin");
  const field = useRef<HTMLInputElement>(null);
  return (
    <div className="mobile-search-field">
      <Search aria-hidden />
      <Input
        ref={field}
        type="search"
        enterKeyHint="search"
        value={value}
        aria-label={label}
        placeholder={label}
        onCompositionStart={() => onComposingChange?.(true)}
        onCompositionEnd={() => onComposingChange?.(false)}
        onChange={(event) => onChange(event.currentTarget.value)}
      />
      {value && (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t("directoryPicker.clear", { label })}
          onClick={() => {
            onChange("");
            field.current?.focus();
          }}
        >
          <X aria-hidden />
        </Button>
      )}
    </div>
  );
}
