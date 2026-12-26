import { ChevronDown, ChevronLeft, ChevronRight, Search } from "lucide-react";
import { DynamicIcon, iconNames, type IconName } from "lucide-react/dynamic";
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover";
import { templateIconName } from "./design";

export function TemplateIcon({ name = "clipboard" }: { name?: string }) {
  const icon = templateIconName(name);
  const color = ["calendar", "receipt", "wallet"].includes(name)
    ? "text-amber-600 dark:text-amber-400"
    : ["package", "users"].includes(name)
      ? "text-teal-600 dark:text-teal-400"
      : "text-sky-600 dark:text-sky-400";
  return (
    <span aria-hidden className={`size-5 shrink-0 ${color}`}>
      {icon && <DynamicIcon key={icon} name={icon} className="size-5" />}
    </span>
  );
}

const pageSize = 42;
const sortedNames = [...iconNames].sort();

export function TemplateIconPicker({
  value,
  disabled,
  onChange,
}: {
  value?: string;
  disabled: boolean;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation("approval");
  const description = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  const selected = templateIconName(value ?? "clipboard");
  const search = query
    .trim()
    .toLowerCase()
    .replace(/[\s_]+/g, "-");
  const matches = search
    ? sortedNames.filter((name) => name.includes(search))
    : sortedNames;
  const total = Math.ceil(matches.length / pageSize);
  const visible = matches.slice(page * pageSize, (page + 1) * pageSize);

  function select(name: IconName) {
    onChange(`lucide:${name}`);
    setOpen(false);
  }

  return (
    <Popover
      open={open && !disabled}
      onOpenChange={(next) => {
        if (next) {
          setQuery("");
          setPage(
            value && selected
              ? Math.floor(sortedNames.indexOf(selected) / pageSize)
              : 0,
          );
        }
        setOpen(next);
      }}
    >
      <PopoverTrigger
        disabled={disabled}
        render={
          <Button
            type="button"
            variant="outline"
            aria-label={t("templateIcon")}
            aria-describedby={description}
            className="w-full min-w-0 justify-start gap-2 font-normal"
          />
        }
      >
        <TemplateIcon name={value} />
        <span className="truncate" id={description} title={selected}>
          {value ? selected : t("iconLibrary")}
        </span>
        <ChevronDown className="ms-auto text-muted-foreground" aria-hidden />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-80 max-w-[calc(100vw-2rem)] max-h-[var(--available-height)] overflow-y-auto p-3"
      >
        <PopoverTitle>{t("iconLibrary")}</PopoverTitle>
        <div className="relative">
          <Search
            aria-hidden
            className="pointer-events-none absolute start-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            className="ps-8"
            aria-label={t("searchIcons")}
            placeholder={t("searchIcons")}
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setPage(0);
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                event.preventDefault();
                if (visible.length === 1) select(visible[0]);
              }
            }}
          />
        </div>
        {matches.length === 0 ? (
          <p role="status" className="py-5 text-center text-muted-foreground">
            {t("noMatchingIcons")}
          </p>
        ) : (
          <div className="grid grid-cols-7 gap-1">
            {visible.map((name) => (
              <Button
                key={name}
                type="button"
                variant={selected === name ? "default" : "ghost"}
                size="icon"
                className="h-9 w-full"
                aria-pressed={selected === name}
                aria-label={name}
                title={name}
                onClick={() => select(name)}
              >
                <DynamicIcon name={name} aria-hidden className="size-5" />
              </Button>
            ))}
          </div>
        )}
        {total > 1 && (
          <div className="flex items-center justify-between border-t pt-2">
            <Button
              type="button"
              size="icon-sm"
              variant="outline"
              aria-label={t("runtime:components.previousPage")}
              disabled={page === 0}
              onClick={() => setPage(page - 1)}
            >
              <ChevronLeft />
            </Button>
            <span
              role="status"
              className="text-xs tabular-nums text-muted-foreground"
            >
              {t("runtime:components.pageOf", { current: page + 1, total })}
            </span>
            <Button
              type="button"
              size="icon-sm"
              variant="outline"
              aria-label={t("runtime:components.nextPage")}
              disabled={page + 1 === total}
              onClick={() => setPage(page + 1)}
            >
              <ChevronRight />
            </Button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
