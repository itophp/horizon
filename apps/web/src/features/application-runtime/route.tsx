import { Alert } from "@/components/ui/alert";
import { RuntimeRouteParams } from "./route-params";
import { useLocation } from "react-router";
import {
  matchApplicationPage,
  navigationKey,
  useRuntimeNavigation,
  useVerifiedRuntimeTarget,
} from "./catalog";
import { ApplicationPage } from "./page";
import "./display-adapters";
import { Loading, ErrorBanner } from "@/components/shared/feedback";
import { useTranslation } from "react-i18next";
import { useSession } from "@/features/identity/auth";

export function DynamicApplicationRoute() {
  const location = useLocation();
  const session = useSession();
  const catalog = useRuntimeNavigation(session);
  const { t } = useTranslation("runtime");
  const target = JSON.stringify([navigationKey(session), location.pathname]);
  const verified = useVerifiedRuntimeTarget(target, catalog);
  if (catalog.isPending) return <Loading />;
  const failure = catalog.isError && (
    <ErrorBanner
      error={catalog.error}
      onRetry={() => void catalog.refetch({ cancelRefetch: false })}
    />
  );
  if (catalog.isError && (!verified || !catalog.data)) return failure;
  const route = matchApplicationPage(
    catalog.data?.routes ?? [],
    location.pathname,
  );
  if (route) {
    const { page, match } = route;
    return (
      <RuntimeRouteParams.Provider value={match.params}>
        {failure}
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
