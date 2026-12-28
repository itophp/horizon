import { Sparkles } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { buttonVariants } from "@/components/ui/button";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { Dashboard } from "@/features/home/dashboard";
import { useSession } from "./auth";
import { ShortcutLinks } from "./console-directory";
import { consoleMenuScope } from "./console-menu-scope";
import { useMenuCatalog } from "./console-menus";
import { ErrorBanner, Loading } from "./shared";

export function HomePage() {
  const { t } = useTranslation();
  const catalog = useMenuCatalog();
  const session = useSession();
  const active = useWorkspaceActive();
  if (!catalog) return null;
  const ai = catalog.routes && catalog.links.find((link) => link.to === "/ai");
  return (
    <section className="console-home">
      {active && (
        <>
          <header>
            <h1>{t("navigation:shortcuts")}</h1>
            {ai && !catalog.shortcuts.includes(ai) && (
              <Link
                to={ai.to}
                className={buttonVariants({ variant: "outline" })}
              >
                <Sparkles aria-hidden />
                {ai.label}
              </Link>
            )}
          </header>
          {catalog.error && (
            <ErrorBanner
              error={catalog.error}
              onRetry={() => void catalog.retry()}
            />
          )}
          {catalog.loading ? (
            <Loading />
          ) : catalog.shortcuts.length ? (
            <ShortcutLinks shortcuts={catalog.shortcuts} />
          ) : (
            !catalog.error && (
              <Empty role="status">
                <EmptyDescription>
                  {t("navigation:noWorkspaceMenus")}
                </EmptyDescription>
              </Empty>
            )
          )}
        </>
      )}
      <Dashboard
        key={consoleMenuScope(session)}
        canUseAI={session.permissions.includes("assistant:use")}
      />
    </section>
  );
}
