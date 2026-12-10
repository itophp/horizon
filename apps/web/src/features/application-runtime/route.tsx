import { Alert } from "@/components/ui/alert";
import { RuntimeRouteParams } from "./route-params";
import { useLocation } from "react-router";
import { matchApplicationPage, useRuntimeNavigation } from "./catalog";
import { ApplicationPage } from "./page";
import "./display-adapters";
import { Loading, ErrorBanner } from "@/features/identity/shared";
import { useTranslation } from "react-i18next";
import { useSession } from "@/features/identity/auth";
export function DynamicApplicationRoute() {
  const location = useLocation();
  const catalog = useRuntimeNavigation(useSession());
  const { t } = useTranslation("runtime");
  if (catalog.isPending) return <Loading />;
  if (catalog.isError) return <ErrorBanner error={catalog.error} />;
  const route = matchApplicationPage(
    catalog.data?.routes ?? [],
    location.pathname,
  );
  if (route) {
    const { page, match } = route;
    return (
      <RuntimeRouteParams.Provider value={match.params}>
        <ApplicationPage
          key={match.pathname}
          applicationId={page.applicationId}
          pageId={page.pageId}
        />
      </RuntimeRouteParams.Provider>
    );
  }
  return <Alert variant="destructive">{t("denied")}</Alert>;
}
