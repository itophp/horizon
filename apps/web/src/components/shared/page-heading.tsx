import { createContext, Fragment, useContext, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";

export type PageBreadcrumb = { label: string; to?: string };

export const MenuPathContext = createContext<readonly PageBreadcrumb[]>([]);

export function PageHeading({
  title,
  parents = [],
  includeHome = true,
  children,
}: {
  title: string;
  parents?: readonly PageBreadcrumb[];
  includeHome?: boolean;
  children?: ReactNode;
}) {
  const { t } = useTranslation("navigation");
  const path = useContext(MenuPathContext);
  const menu = path.filter(
    (item) => !item.to || !parents.some((parent) => parent.to === item.to),
  );
  const trail = includeHome
    ? [{ label: t("home"), to: "/home" }, ...menu, ...parents]
    : parents;
  return (
    <header className="admin-page-heading">
      <Breadcrumb className="min-w-0">
        <BreadcrumbList className="gap-x-1.5 gap-y-1 text-xs/4 wrap-anywhere">
          {trail.map(({ label, to }, index) => (
            <Fragment key={to ?? index}>
              <BreadcrumbItem>
                {to ? (
                  <BreadcrumbLink
                    className="rounded-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                    render={<Link to={to} />}
                  >
                    {label}
                  </BreadcrumbLink>
                ) : (
                  label
                )}
              </BreadcrumbItem>
              <BreadcrumbSeparator className="[&>svg]:size-3" />
            </Fragment>
          ))}
          <BreadcrumbItem>
            <h1>
              <BreadcrumbPage
                role={undefined}
                aria-disabled={undefined}
                className="font-semibold"
              >
                {title}
              </BreadcrumbPage>
            </h1>
          </BreadcrumbItem>
        </BreadcrumbList>
      </Breadcrumb>
      <div className="heading-actions">{children}</div>
    </header>
  );
}
