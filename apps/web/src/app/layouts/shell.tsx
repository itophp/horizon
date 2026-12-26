import { Sidebar, SidebarProvider } from "@/components/ui/sidebar";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { useIdentityMe } from "@/api/generated/baseline";
import { NavLink, Outlet } from "react-router";
import { useTranslation } from "react-i18next";
import {
  Blocks,
  LayoutDashboard,
  Layers,
  Globe2,
  ArrowUpRight,
} from "lucide-react";
import { changeLanguage } from "@/i18n";
import { Watermark } from "./watermark";
export function Shell() {
  const { t, i18n } = useTranslation(["common", "navigation"]);
  // Public examples can reuse a verified session without starting a login check.
  const session = useIdentityMe({ query: { enabled: false } });
  const account =
    session.isSuccess && session.data.status === 200
      ? session.data.data.account
      : undefined;
  return (
    <SidebarProvider className="app-shell">
      <Watermark displayName={account?.username} />
      <a className="skip-link" href="#content">
        {t("navigation:skip")}
      </a>
      <Sidebar
        collapsible="none"
        role="complementary"
        className="sidebar h-auto"
      >
        <div className="brand">
          <span className="brand-mark">
            <Blocks size={22} />
          </span>
          <div>
            <strong>{t("appName")}</strong>
            <small>{t("workspace")}</small>
          </div>
        </div>
        <nav aria-label={t("navigation:main")}>
          <NavLink to="/foundation" end>
            <LayoutDashboard size={18} />
            {t("navigation:overview")}
            <ArrowUpRight size={14} />
          </NavLink>
          <NavLink to="/architecture">
            <Layers size={18} />
            {t("navigation:principles")}
          </NavLink>
        </nav>
        <div className="sidebar-note">
          <span className="status-dot" />
          {t("framework")}
        </div>
      </Sidebar>
      <div className="workspace">
        <header className="topbar">
          <span>{t("workspace")}</span>
          <label className="language">
            <Globe2 size={16} />
            <span className="sr-only">{t("language")}</span>
            <ChoiceSelect
              aria-label={t("language")}
              value={i18n.resolvedLanguage ?? "en"}
              onChange={(nextValue) => {
                void changeLanguage(nextValue);
              }}
              options={[
                { value: "en", label: t("english") },
                { value: "zh-CN", label: t("chinese") },
              ]}
            />
          </label>
        </header>
        <main id="content">
          <Outlet />
        </main>
        <footer>{t("footer")}</footer>
      </div>
    </SidebarProvider>
  );
}
