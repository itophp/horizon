import { FieldError } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { ChoiceSelect } from "./ui/choice-select";
import { useBranding, PublishedLogo } from "@/features/governance/branding";
import { useState } from "react";
import { Navigate, parsePath, useParams, useLocation } from "react-router";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";
import { ArrowRight, Eye, EyeOff, LockKeyhole, Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useTheme } from "@/app/providers/theme";
import { changeLanguage } from "@/i18n";
import { ApiError } from "@/api/client/request";
import { useAuth } from "@/features/identity/auth";
import { LoginVerificationDialog } from "@/features/identity/login-verification-dialog";
import { ErrorBanner } from "@/components/shared/feedback";
import { validationText } from "@/lib/error-text";
import { BrandMark } from "@/features/identity/brand-mark";
import { FederationProviders } from "@/features/identity/federation-providers";
import { LoginIdentityOptions } from "@/features/identity/login-identity-options";
import { PasswordRecovery } from "@/features/identity/password-recovery";
import { LiquidLens } from "./liquid-lens";
import { WeComButton } from "./wecom-login";

const schema = z.object({
  username: z
    .string()
    .min(3, {
      error: (issue) =>
        issue.input === "" ? "required" : "loginUsernameLength",
    })
    .max(80, "loginUsernameLength"),
  password: z
    .string()
    .min(1, { message: "required" })
    .max(128, "loginPasswordLength"),
});

export function LoginPage() {
  const { application } = useParams();
  return <LoginForm key={application} application={application} />;
}

function loginDestination(state: unknown) {
  const requested =
    typeof state === "object" && state !== null && "returnTo" in state
      ? state.returnTo
      : undefined;
  if (typeof requested === "string") {
    const { pathname } = parsePath(requested);
    if (
      pathname === "/home" ||
      pathname === "/me" ||
      pathname === "/approval" ||
      (pathname?.startsWith("/approval/") &&
        new URL(pathname, window.location.origin).pathname === pathname)
    ) {
      return requested;
    }
  }
  return "/home";
}

function LoginForm({ application }: { application?: string }) {
  const { t, i18n } = useTranslation();
  const brand = useBranding();
  const notice = brand.text("branding.notice", "");
  const auth = useAuth();
  const location = useLocation();
  const { theme, toggle } = useTheme();
  const [visible, setVisible] = useState(false);
  const [help, setHelp] = useState(false);
  const [pendingCredentials, setPendingCredentials] =
    useState<z.infer<typeof schema>>();
  const [error, setError] = useState<unknown>(null);
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { username: "", password: "" },
  });
  if (auth.profile) {
    return <Navigate to={loginDestination(location.state)} replace />;
  }
  if (auth.loginOnly) return <LoginIdentityOptions />;
  return (
    <main className="login-screen">
      <div className="login-container">
        <header className="login-header">
          <div className="console-brand">
            <PublishedLogo />
            <BrandMark />
            <strong>{brand.text("branding.name", t("admin:brand"))}</strong>
          </div>
          <div className="login-controls">
            <LiquidLens />
            <ChoiceSelect
              aria-label={t("common:language")}
              value={i18n.resolvedLanguage ?? "en"}
              onChange={(nextValue) => {
                void changeLanguage(nextValue);
              }}
              options={[
                { value: "en", label: t("admin:locale.en") },
                { value: "zh-CN", label: t("admin:locale.zh") },
              ]}
            />
            <Button
              type="button"
              variant="ghost"
              className="icon-button"
              aria-label={t("admin:theme.toggle")}
              onClick={toggle}
            >
              {theme === "dark" ? <Sun size={17} /> : <Moon size={17} />}
            </Button>
          </div>
        </header>
        <section className="login-form-wrap">
          <h1>{brand.text("branding.loginTitle", t("admin:login.welcome"))}</h1>
          <p className="login-subtitle">
            {brand.text("branding.loginDescription", t("admin:login.subtitle"))}
          </p>
          {notice && <p className="login-notice">{notice}</p>}
          <form
            noValidate
            onSubmit={form.handleSubmit(async (credentials) => {
              setError(null);
              try {
                await auth.signIn(credentials, application);
              } catch (cause) {
                if (
                  cause instanceof ApiError &&
                  cause.code === "mfa_required"
                ) {
                  form.resetField("password");
                  setPendingCredentials(credentials);
                } else {
                  setError(cause);
                }
              }
            })}
          >
            {!!error && <ErrorBanner error={error} />}
            <label className="login-field">
              <span id="login-account-label">{t("admin:login.username")}</span>
              <Input
                autoComplete="username"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                enterKeyHint="next"
                aria-labelledby="login-account-label"
                aria-describedby={
                  form.formState.errors.username
                    ? "login-account-error"
                    : undefined
                }
                placeholder={t("admin:login.usernamePlaceholder")}
                aria-invalid={!!form.formState.errors.username}
                {...form.register("username")}
              />
              {form.formState.errors.username && (
                <FieldError
                  render={<small />}
                  id="login-account-error"
                  className="field-error"
                >
                  {validationText(form.formState.errors.username.message, t)}
                </FieldError>
              )}
            </label>
            <div className="password-label">
              <label htmlFor="sign-in-password">
                {t("admin:login.password")}
              </label>
              <Button
                variant="ghost"
                type="button"
                onClick={() => setHelp(true)}
              >
                {t("admin:login.forgot")}
              </Button>
            </div>
            <div className="password-input">
              <Input
                id="sign-in-password"
                type={visible ? "text" : "password"}
                autoComplete="current-password"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                enterKeyHint="go"
                placeholder={t("admin:login.passwordPlaceholder")}
                aria-invalid={!!form.formState.errors.password}
                aria-describedby={
                  form.formState.errors.password
                    ? "login-password-error"
                    : undefined
                }
                {...form.register("password")}
              />
              <Button
                variant="ghost"
                type="button"
                aria-label={
                  visible
                    ? t("admin:login.hidePassword")
                    : t("admin:login.showPassword")
                }
                onClick={() => setVisible((value) => !value)}
              >
                {visible ? <EyeOff size={16} /> : <Eye size={16} />}
              </Button>
            </div>
            {form.formState.errors.password && (
              <FieldError
                render={<small />}
                className="field-error"
                id="login-password-error"
              >
                {validationText(form.formState.errors.password.message, t)}
              </FieldError>
            )}
            <Button
              className="login-submit"
              type="submit"
              disabled={form.formState.isSubmitting || !!pendingCredentials}
            >
              {form.formState.isSubmitting ? (
                <Spinner aria-hidden className="size-[16px] animate-spin" />
              ) : (
                t("admin:login.signIn")
              )}
              {!form.formState.isSubmitting && <ArrowRight size={16} />}
            </Button>
          </form>
          {pendingCredentials && (
            <LoginVerificationDialog
              onClose={() => setPendingCredentials(undefined)}
              onVerify={(factor) =>
                auth.signIn({ ...pendingCredentials, ...factor }, application)
              }
            />
          )}
          {help && (
            <PasswordRecovery
              key={application}
              application={application}
              onClose={() => setHelp(false)}
            />
          )}
          {!application && <WeComButton />}
          {!application && <FederationProviders purpose="login" />}
          <div className="login-secure">
            <LockKeyhole size={12} />
            {t("admin:login.secure")}
          </div>
        </section>
        <footer className="login-form-footer">
          <span>
            {t("admin:login.copyright", { year: new Date().getFullYear() })}
          </span>
          <span>{brand.text("branding.footer", t("admin:login.footer"))}</span>
          {brand.text("branding.contact", "") && (
            <span>{brand.text("branding.contact", "")}</span>
          )}
        </footer>
      </div>
    </main>
  );
}
