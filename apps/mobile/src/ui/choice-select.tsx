import { useId, useState, type ComponentProps } from "react";
import { ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { ChoiceSelect as RuntimeChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Sheet, SheetTrigger } from "@/components/ui/sheet";
import { MobileOption } from "./option";
import { MobileList } from "./list";
import { MobilePanel } from "./panel";
import { MobileSearch } from "./search";
import { useChoice } from "./use-choice";

type Props = Omit<ComponentProps<typeof RuntimeChoiceSelect>, "className"> & {
  className?: string;
};

export function ChoiceSelect({
  value,
  defaultValue,
  onChange,
  options,
  disabled,
  required,
  placeholder,
  name,
  size = "default",
  ...trigger
}: Props) {
  const { t } = useTranslation("runtime");
  const description = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const { current, select } = useChoice({
    options,
    value,
    defaultValue,
    onChange,
  });
  const selected = options.find((option) => option.value === current);
  const searchable =
    options.length > 8 &&
    options.every((option) => typeof option.label === "string");
  const term = searchable && query.trim().toLocaleLowerCase();
  const visible = term
    ? options.filter((option) =>
        String(option.label).toLocaleLowerCase().includes(term),
      )
    : options;

  function choose(next: string) {
    setOpen(false);
    select(next);
  }

  return (
    <Sheet
      open={open && !disabled}
      onOpenChange={(next) => {
        if (next) setQuery("");
        setOpen(next);
      }}
    >
      <SheetTrigger
        {...trigger}
        role="combobox"
        disabled={disabled}
        aria-required={required}
        aria-describedby={[description, trigger["aria-describedby"]]
          .filter(Boolean)
          .join(" ")}
        data-size={size}
        data-slot="select-trigger"
        render={
          <Button
            type="button"
            variant="ghost"
            className="mobile-picker-trigger"
          />
        }
      >
        <span
          data-slot="select-value"
          id={description}
          data-empty={!selected || undefined}
        >
          {selected?.label ?? placeholder ?? t("choose")}
        </span>
        <ChevronRight aria-hidden />
      </SheetTrigger>
      {name && (
        <Input
          type="hidden"
          name={name}
          disabled={disabled}
          value={current ?? ""}
        />
      )}
      <MobilePanel title={trigger["aria-label"] ?? t("choose")} size="list">
        {searchable && (
          <MobileSearch label={t("search")} value={query} onChange={setQuery} />
        )}
        <MobileList>
          {visible.length === 0 && (
            <p role="status">{t("admin:directoryPicker.empty")}</p>
          )}
          {visible.map((option) => (
            <MobileOption
              key={option.value}
              selected={current === option.value}
              disabled={option.disabled}
              onClick={() => choose(option.value)}
            >
              {option.label}
            </MobileOption>
          ))}
        </MobileList>
      </MobilePanel>
    </Sheet>
  );
}
