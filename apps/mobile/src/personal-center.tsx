import { useState } from "react";
import { Languages, LogOut, Moon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { initials, StatusBadge } from "@/features/identity/shared";
import { ErrorBanner } from "@/components/shared/feedback";
import { ChoiceSelect } from "./ui/choice-select";
import { MobileCell, MobileList } from "./ui/list";
import { useTheme } from "@/app/providers/theme";
import { useAuth, useSession } from "@/features/identity/auth";
import { changeLanguage } from "@/i18n";

export function PersonalCenter() {
  const navigate = useNavigate();
  const { t, i18n } = useTranslation();
  const { theme, toggle } = useTheme();
  const { account, actingOrganizationName } = useSession();
  const auth = useAuth();
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  async function signOut() {
    setBusy(true);
    setError(null);
    try {
      await auth.signOut();
      await navigate("/login", { replace: true });
    } catch (err) {
      setError(err);
      setBusy(false);
    }
  }
  return (
    <div className="mobile-settings">
      <h1>{t("mobile:profile")}</h1>
      <div className="profile-account">
        <span className="mobile-avatar" aria-hidden>
          {initials(account.username)}
        </span>
        <div>
          <div className="profile-name">
            <strong>{account.username}</strong>
            <StatusBadge status={account.status} />
          </div>
          {actingOrganizationName && <p>{actingOrganizationName}</p>}
        </div>
      </div>
      <h2>{t("mobile:account")}</h2>
      <MobileList inset>
        <MobileCell icon={Languages} label={t("mobile:language")}>
          <ChoiceSelect
            aria-label={t("mobile:language")}
            value={i18n.resolvedLanguage ?? "en"}
            onChange={(language) =>
              void changeLanguage(language).catch(setError)
            }
            options={[
              { value: "zh-CN", label: t("admin:locale.zh") },
              { value: "en", label: t("admin:locale.en") },
            ]}
          />
        </MobileCell>
        <MobileCell icon={Moon} label={t("mobile:dark")}>
          <Switch
            checked={theme === "dark"}
            onCheckedChange={toggle}
            aria-label={t("mobile:dark")}
          />
        </MobileCell>
      </MobileList>
      {!!error && <ErrorBanner error={error} />}
      <Button
        className="sign-out"
        variant="outline"
        disabled={busy}
        onClick={() => void signOut()}
      >
        <LogOut />
        {t("mobile:signOut")}
      </Button>
    </div>
  );
}
