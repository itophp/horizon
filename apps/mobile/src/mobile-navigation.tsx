import { AtSign, CheckCheck, Clock3, Inbox, Plus, Send } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { LiquidLens } from "./liquid-lens";
import type { Destinations, Feed } from "./destinations";

export function InboxSwitch({
  nav,
  link,
}: {
  nav: Destinations;
  link: (box: Feed) => string;
}) {
  const { t } = useTranslation("mobile");
  if (
    !(nav.box === "pending" || nav.box === "processed") ||
    !nav.list("pending") ||
    !nav.list("processed")
  )
    return null;
  return (
    <nav
      className="inbox-switch"
      data-processed={nav.box === "processed"}
      aria-label={t("inbox")}
    >
      <Link
        replace
        aria-current={nav.box === "pending" ? "page" : undefined}
        to={link("pending")}
      >
        <Clock3 />
        {t("pending")}
      </Link>
      <Link
        replace
        aria-current={nav.box === "processed" ? "page" : undefined}
        to={link("processed")}
      >
        <CheckCheck />
        {t("processed")}
      </Link>
    </nav>
  );
}

export function ApprovalDock({
  nav,
  link,
  inbox,
}: {
  nav: Destinations;
  link: (box: Feed) => string;
  inbox: Feed;
}) {
  const { t } = useTranslation("mobile");
  const tabs = [
    { box: inbox, label: "inbox", icon: Inbox },
    { box: "cc", label: "cc", icon: AtSign },
    { box: "sent", label: "sent", icon: Send },
  ] as const;
  return (
    <nav className="approval-dock" aria-label={t("title")}>
      <div className="dock-tabs">
        <LiquidLens />
        {tabs.map(
          ({ box, label, icon: Icon }) =>
            nav.list(box) && (
              <Link
                key={label}
                to={link(box)}
                replace
                aria-current={nav.box === box ? "page" : undefined}
              >
                <Icon aria-hidden />
                <span>{t(label)}</span>
              </Link>
            ),
        )}
      </div>
      {nav.apply && (
        <Link
          className="new-request"
          to={nav.apply}
          aria-label={t("available")}
        >
          <Plus aria-hidden />
          <span>{t("apply")}</span>
        </Link>
      )}
    </nav>
  );
}
