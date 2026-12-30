import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { I18nextProvider, useTranslation } from "react-i18next";
import {
  ChevronLeft,
  RefreshCw,
  Search,
  SlidersHorizontal,
  X,
} from "lucide-react";
import { Link, Navigate, useLocation, useNavigate } from "react-router";
import { Button } from "@/components/ui/button";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { useSession } from "@/features/identity/auth";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import {
  useRuntimeNavigation,
  useVerifiedRuntimeTarget,
} from "@/features/application-runtime/catalog";
import { RouteDocumentTitle } from "@/app/router/document-title";
import { ApprovalDock, InboxSwitch } from "./mobile-navigation";
import { LiquidLens } from "./liquid-lens";
import { destinations, type Feed, type Destinations } from "./destinations";
import { useFeedGestures } from "./gestures";

// Shorten mobile actions without mutating the desktop translation store.
function useApprovalMessages(box: Feed | undefined, form: boolean) {
  const { i18n } = useTranslation();
  const language = i18n.language;
  return useMemo(() => {
    if (!box && !form) return i18n;
    const local = i18n.cloneInstance({
      lng: language,
      forkResourceStore: true,
      initAsync: false,
    });
    if (form) {
      local.addResources(language, "approval", {
        save: i18n.t("mobile:draftAction"),
        "route.staleDepartment": i18n.t("mobile:staleDepartment"),
        "route.unavailable": i18n.t("mobile:routeUnavailable"),
        instancesTitle: i18n.t("mobile:mineAction"),
        chooseForStep: i18n.t("mobile:pickApprover"),
        addChoice: i18n.t("mobile:addApprover"),
        "route.chooseOne": i18n.t("mobile:fillApprover"),
        "route.confirmHint": i18n.t("mobile:copyHint"),
      });
      return local;
    }
    local.addResource(
      language,
      "approval",
      "feed.empty",
      i18n.t(`mobile:${box}Empty`),
    );
    local.addResource(
      language,
      "approval",
      "feed.wecom",
      i18n.t("mobile:wecom"),
    );
    return local;
  }, [i18n, language, box, form]);
}

export function ApprovalLayout() {
  const session = useSession();
  const { pathname } = useLocation();
  const catalog = useRuntimeNavigation(session, { poll: true });
  const verified = useVerifiedRuntimeTarget(pathname, catalog);
  const { t } = useTranslation("mobile");
  const nav = destinations(catalog.data?.routes ?? [], pathname);
  const retry = () => void catalog.refetch({ cancelRefetch: false });
  if (catalog.isPending) return <Loading />;
  if (catalog.isSuccess && !nav.allowed && nav.landing)
    return <Navigate to={nav.landing} replace />;

  return (
    <>
      <RouteDocumentTitle routes={catalog.data?.routes} />
      {!verified || !nav.allowed ? (
        <section className="mobile-access">
          <Link to="/home" replace className="return-home">
            <ChevronLeft />
            {t("home")}
          </Link>
          {catalog.isError ? (
            <ErrorBanner error={catalog.error} onRetry={retry} />
          ) : (
            <>
              <p role="status">{t("noAccess")}</p>
              <Button variant="outline" onClick={retry}>
                <RefreshCw />
                {t("retry")}
              </Button>
            </>
          )}
        </section>
      ) : (
        <ApprovalStack nav={nav} />
      )}
    </>
  );
}

type History = {
  path: string;
  previous?: string;
  inbox: Feed;
  lists: Partial<Record<Feed, string>>;
  lastList?: string;
  templates?: string;
  tool?: "search" | "filters";
};

function ApprovalStack({ nav }: { nav: Destinations }) {
  const { t } = useTranslation("mobile");
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  const { box, id } = nav;
  const content = useRef<HTMLElement>(null);
  const [state, update] = useState<History>({
    path: "",
    inbox: "pending",
    lists: {},
  });
  const path = pathname + search;
  const params = new URLSearchParams(search);
  const hasFilters = ["template", "applicant", "from", "to", "status"].some(
    (key) => params.has(key),
  );

  // Keep each inbox's URL so reopening a tab also restores its real filters.
  if (state.path !== path) {
    const changed = state.path.split("?")[0] !== pathname;
    update({
      path,
      previous: changed ? state.path : state.previous,
      inbox: box === "processed" || box === "pending" ? box : state.inbox,
      lists: box ? { ...state.lists, [box]: path } : state.lists,
      lastList: box ? path : state.lastList,
      templates: id === "approval.available" ? path : state.templates,
      tool: changed
        ? params.has("q")
          ? "search"
          : hasFilters
            ? "filters"
            : undefined
        : state.tool,
    });
  }
  const link = (key: Feed) => state.lists[key] ?? nav.list(key)!;
  const inbox = nav.list(state.inbox) ? state.inbox : "processed";
  const goBack = () => {
    const parent =
      id === "approval.available" ? (state.lastList ?? "/home") : nav.backTo;
    if (
      parent &&
      state.previous &&
      state.previous.split("?")[0] === parent.split("?")[0]
    ) {
      void navigate(-1);
    } else {
      const templates = id === "approval.apply" && state.templates;
      void navigate(templates || parent || nav.landing || "/approval", {
        replace: true,
      });
    }
  };
  const toggle = (tool: "search" | "filters") => {
    content.current
      ?.querySelector(".workspace-tab:not([hidden])")
      ?.scrollTo?.(0, 0);
    update({ ...state, tool: state.tool === tool ? undefined : tool });
    if (tool === "search" && state.tool === tool && params.has("q")) {
      params.delete("q");
      void navigate({ pathname, search: params.toString() }, { replace: true });
    }
  };
  useLayoutEffect(() => {
    if (state.tool === "search") {
      content.current
        ?.querySelector<HTMLInputElement>(
          '.workspace-tab:not([hidden]) input[type="search"]',
        )
        ?.focus({ preventScroll: true });
    }
  }, [pathname, state.tool]);

  const messages = useApprovalMessages(box, id === "approval.apply");
  const title = box
    ? box === "cc" || box === "sent"
      ? box
      : "title"
    : id === "approval.available"
      ? "available"
      : id === "approval.apply"
        ? "form"
        : "detail";
  const { gestures, distance, refreshing } = useFeedGestures(
    nav,
    (key) => void navigate(link(key), { replace: true }),
  );
  return (
    <div
      className="approval-stack"
      data-page={id}
      data-tool={state.tool}
      data-feed={!!box}
      onKeyDown={(event) => {
        if (event.key === "Escape" && !event.defaultPrevented && state.tool)
          toggle(state.tool);
      }}
    >
      <header className="approval-bar">
        {box ? (
          <Link
            to="/home"
            replace
            className="round-action"
            aria-label={t("home")}
          >
            <LiquidLens />
            <ChevronLeft aria-hidden />
          </Link>
        ) : (
          <Button
            className="round-action"
            aria-label={t("back")}
            variant="ghost"
            onClick={goBack}
          >
            <LiquidLens />
            <ChevronLeft />
          </Button>
        )}
        <h1>{t(title)}</h1>
        {box && (
          <div className="approval-tools">
            <LiquidLens />
            <Button
              variant="ghost"
              aria-label={t(state.tool === "search" ? "closeSearch" : "search")}
              aria-expanded={state.tool === "search"}
              aria-controls="requests"
              data-active={params.has("q")}
              onClick={() => toggle("search")}
            >
              {state.tool === "search" ? <X /> : <Search />}
            </Button>
            <Button
              variant="ghost"
              aria-label={hasFilters ? t("activeFilters") : t("filters")}
              aria-expanded={state.tool === "filters"}
              aria-controls="requests"
              data-active={hasFilters}
              onClick={() => toggle("filters")}
            >
              {state.tool === "filters" ? <X /> : <SlidersHorizontal />}
            </Button>
          </div>
        )}
      </header>
      <InboxSwitch nav={nav} link={link} />
      <main id="requests" ref={content} {...gestures}>
        {(distance > 0 || refreshing) && (
          <div
            className="pull-progress"
            role="status"
            style={{ height: refreshing ? 46 : distance }}
          >
            <RefreshCw
              className={refreshing ? "animate-spin" : ""}
              style={{ rotate: distance * 4 + "deg" }}
            />
            {t(refreshing ? "loading" : distance >= 52 ? "refresh" : "pull")}
          </div>
        )}
        <I18nextProvider i18n={messages}>
          <WorkspaceHost />
        </I18nextProvider>
      </main>
      {box && <ApprovalDock nav={nav} link={link} inbox={inbox} />}
    </div>
  );
}
