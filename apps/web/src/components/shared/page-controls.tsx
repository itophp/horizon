import { cn } from "cn";
import { ChevronsLeft } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link, type To } from "react-router";
import { Button } from "@/components/ui/button";
import {
  Pagination,
  PaginationContent,
  PaginationItem,
  PaginationLink,
  PaginationNext,
  PaginationPrevious,
} from "@/components/ui/pagination";

type PageAction = {
  label: string;
  disabled?: boolean;
} & (
  | { to: To; onClick?: never }
  | { onClick: () => void; to?: never }
  | { disabled: true; to?: never; onClick?: never }
);

function pageControl(action: PageAction, compact: boolean) {
  const size = compact ? "icon-sm" : "default";
  return {
    size,
    "aria-label": action.label,
    render:
      action.to !== undefined && !action.disabled ? (
        <Link to={action.to} />
      ) : (
        <Button
          type="button"
          variant="ghost"
          size={size}
          disabled={action.disabled}
          onClick={action.onClick}
        />
      ),
  } as const;
}

export function PageControls({
  label,
  className,
  summary,
  current,
  compact = false,
  first,
  previous,
  next,
}: {
  label?: string;
  className?: string;
  summary?: string;
  current?: string;
  compact?: boolean;
  first?: PageAction;
  previous?: PageAction;
  next: PageAction;
}) {
  const { t } = useTranslation("common");
  return (
    <Pagination
      aria-label={label ?? t("pagination")}
      className={cn("flex-wrap justify-end gap-x-3 gap-y-1", className)}
    >
      {summary && (
        <span className="me-auto text-xs text-muted-foreground">{summary}</span>
      )}
      <PaginationContent className="flex-wrap justify-end">
        {first && (
          <PaginationItem>
            <PaginationLink {...pageControl(first, compact)}>
              <ChevronsLeft
                data-icon="inline-start"
                className="cn-rtl-flip"
                aria-hidden
              />
              {!compact && (
                <span className="hidden sm:block">{first.label}</span>
              )}
            </PaginationLink>
          </PaginationItem>
        )}
        {previous && (
          <PaginationItem>
            <PaginationPrevious
              {...pageControl(previous, compact)}
              text={compact ? undefined : previous.label}
            />
          </PaginationItem>
        )}
        {current && (
          <PaginationItem
            aria-current="page"
            className="px-2 text-xs text-muted-foreground"
          >
            {current}
          </PaginationItem>
        )}
        <PaginationItem>
          <PaginationNext
            {...pageControl(next, compact)}
            text={compact ? undefined : next.label}
          />
        </PaginationItem>
      </PaginationContent>
    </Pagination>
  );
}
