import {
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { useTranslation } from "react-i18next";
import { Check, ChevronDown, ChevronRight, Search, X } from "lucide-react";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

type Department = {
  id: number;
  label: string;
  code?: string;
  parentId?: number;
};
type Row = { item: Department; level: number; expanded?: boolean };
function name(item: Department) {
  return item.code
    ? [item.label, item.code].filter(Boolean).join(" · ")
    : item.label;
}

// Preserve directory order. Only link departments included in this response.
function visibleRows(items: Department[], term: string, closed: Set<number>) {
  const byId = new Map(items.map((item) => [item.id, item]));
  const children = new Map<number, Department[]>();
  const included = new Set<number>();
  for (const item of byId.values()) {
    if (!name(item).toLocaleLowerCase().includes(term)) continue;
    let next: Department | undefined = item;
    while (next && !included.has(next.id)) {
      included.add(next.id);
      next = byId.get(next.parentId ?? 0);
    }
  }
  for (const item of byId.values()) {
    if (!included.has(item.id)) continue;
    const parent =
      item.parentId && included.has(item.parentId) ? item.parentId : 0;
    const group = children.get(parent) ?? [];
    group.push(item);
    children.set(parent, group);
  }
  const rows: Row[] = [];
  function append(parent: number, level: number) {
    for (const item of children.get(parent) ?? []) {
      const expanded = children.has(item.id)
        ? !!term || !closed.has(item.id)
        : undefined;
      rows.push({ item, level, expanded });
      if (expanded) append(item.id, level + 1);
    }
  }
  append(0, 1);
  return rows;
}

export function DepartmentPicker({
  items,
  id,
  label,
  selected,
  disabled,
  onChange,
  onOpenChange,
  status,
}: {
  items: Department[];
  id: number;
  label: string;
  selected?: Department;
  disabled: boolean;
  onChange: (id: number) => void;
  onOpenChange?: (open: boolean) => void;
  status?: ReactNode;
}) {
  const { t } = useTranslation("approval");
  const { t: directory } = useTranslation("admin", {
    keyPrefix: "directoryPicker",
  });
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [closed, setClosed] = useState(new Set<number>());
  const term = query.trim().toLocaleLowerCase();
  const rows = useMemo(
    () => visibleRows(items, term, closed),
    [items, term, closed],
  );
  const tree = useRef<HTMLDivElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const current = items.find((d) => d.id === id) ?? selected;
  const selectedIndex = rows.findIndex((row) => row.item.id === id);
  function show(next: boolean) {
    setOpen(next);
    onOpenChange?.(next);
    if (!next) {
      setQuery("");
      setClosed(new Set());
    }
  }
  function choose(value: number) {
    show(false);
    onChange(value);
  }
  function toggle(value: number) {
    const next = new Set(closed);
    if (!next.delete(value)) next.add(value);
    setClosed(next);
  }
  function focus(index: number) {
    if (index < 0) search.current?.focus();
    else {
      const options =
        tree.current?.querySelectorAll<HTMLElement>('[role="treeitem"]');
      options?.[index]?.focus();
    }
  }
  function navigate(e: KeyboardEvent, index: number) {
    const { item, expanded } = rows[index];
    switch (e.key) {
      case "ArrowDown":
        focus(index + 1);
        break;
      case "ArrowUp":
        focus(index - 1);
        break;
      case "Home":
        focus(0);
        break;
      case "End":
        focus(rows.length - 1);
        break;
      case "ArrowRight":
        if (expanded === false) toggle(item.id);
        else if (expanded) focus(index + 1);
        break;
      case "ArrowLeft":
        if (expanded && !term) toggle(item.id);
        else focus(rows.findIndex((row) => row.item.id === item.parentId));
        break;
      default:
        return;
    }
    e.preventDefault();
  }
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      <Popover open={open && !disabled} onOpenChange={show}>
        <PopoverTrigger
          render={
            <Button type="button" variant="outline" disabled={disabled} />
          }
          aria-label={label}
          className="min-w-0 flex-1 justify-between gap-2 font-normal"
        >
          <span
            className={current ? "truncate" : "truncate text-muted-foreground"}
          >
            {current ? name(current) : label}
          </span>
          <ChevronDown className="size-4 text-muted-foreground" />
        </PopoverTrigger>
        <PopoverContent
          align="start"
          aria-label={label}
          className="w-[max(18rem,var(--anchor-width))] max-w-[calc(100vw-2rem)] gap-2 p-2"
        >
          <div className="relative">
            <Search className="pointer-events-none absolute start-2.5 top-2 size-4 text-muted-foreground" />
            <Input
              ref={search}
              className="ps-8"
              placeholder={t("searchDepartment")}
              aria-label={t("searchDepartment")}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown" && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  focus(0);
                }
              }}
            />
          </div>
          {status ??
            (!rows.length ? (
              <p
                role="status"
                className="p-3 text-center text-xs text-muted-foreground"
              >
                {directory("empty")}
              </p>
            ) : (
              <div
                ref={tree}
                role="tree"
                aria-label={label}
                className="max-h-72 space-y-0.5 overflow-auto overscroll-contain"
              >
                {rows.map(({ item, level, expanded }, index) => (
                  <div
                    key={item.id}
                    className="flex min-w-max items-center rounded-md hover:bg-muted has-focus-visible:ring-1 has-focus-visible:ring-inset has-focus-visible:ring-ring data-[selected=true]:bg-primary/10"
                    data-selected={id === item.id}
                    style={{ paddingInlineStart: (level - 1) * 16 }}
                  >
                    {expanded !== undefined && !term ? (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        tabIndex={-1}
                        aria-label={t(
                          expanded ? "collapseDepartment" : "expandDepartment",
                          { name: item.label },
                        )}
                        onClick={() => toggle(item.id)}
                      >
                        {expanded ? <ChevronDown /> : <ChevronRight />}
                      </Button>
                    ) : (
                      <span className="w-6" />
                    )}
                    <Button
                      variant="ghost"
                      type="button"
                      role="treeitem"
                      tabIndex={index === Math.max(0, selectedIndex) ? 0 : -1}
                      aria-level={level}
                      aria-expanded={expanded}
                      aria-selected={id === item.id}
                      aria-label={name(item)}
                      className="flex flex-1 justify-start gap-2 rounded-md px-1.5 text-start text-sm font-normal aria-selected:font-medium aria-selected:text-primary"
                      onKeyDown={(e) => navigate(e, index)}
                      onClick={() => choose(item.id)}
                    >
                      {item.label}
                      {item.code && (
                        <span className="text-xs text-muted-foreground">
                          {item.code}
                        </span>
                      )}
                      {id === item.id && <Check className="ms-auto size-4" />}
                    </Button>
                  </div>
                ))}
              </div>
            ))}
        </PopoverContent>
      </Popover>
      {id > 0 && !disabled && (
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={directory("clear", { label })}
          onClick={() => choose(0)}
        >
          <X />
        </Button>
      )}
    </div>
  );
}
