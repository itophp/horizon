import { lazy, Suspense } from "react";
import { useTranslation } from "react-i18next";
import { useMatch } from "react-router";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import {
  useWorkspaceActive,
  WorkspacePanel,
} from "@/features/application-runtime/workspace";
import { Dashboard } from "@/features/home/dashboard";
import { useSession } from "./auth";
import { ShortcutLinks } from "./console-directory";
import { consoleMenuScope } from "./console-menu-scope";
import { useMenuCatalog } from "./console-menus";
import { ErrorBanner, Loading } from "./shared";

const AiPage = lazy(async () => ({
  default: (await import("@/features/ai/page")).AiPage,
}));

export function HomePage() {
  const { t } = useTranslation();
  const catalog = useMenuCatalog();
  const session = useSession();
  const active = useWorkspaceActive();
  const home = !!useMatch("/home");
  const canUseAI = session.permissions.includes("assistant:use");
  const scope = consoleMenuScope(session);
  return (
    <section className={home ? "console-home" : "ai-route"}>
      <WorkspacePanel visible={home} className="console-home-main">
        {home && active && catalog && (
          <>
            <h1>{t("navigation:shortcuts")}</h1>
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
        {catalog && <Dashboard key={scope} canUseAI={canUseAI} />}
      </WorkspacePanel>
      {(!home || canUseAI) && (
        <Suspense fallback={<Loading />}>
          <AiPage key={scope} embedded={home} />
        </Suspense>
      )}
    </section>
  );
}
