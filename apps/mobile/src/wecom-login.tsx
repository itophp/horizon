import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { ArrowLeft, LogIn, RefreshCw } from "lucide-react";
import { ApiError } from "@/api/client/request";
import {
  identityStartFederation,
  identityCompleteFederation,
  identityCompleteFederationSecondFactor,
} from "@/api/generated/baseline";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useAuth } from "@/features/identity/auth";
import { LoginVerificationDialog } from "@/features/identity/login-verification-dialog";
import { BrandMark } from "@/features/identity/brand-mark";

function insideWeCom() {
  return /\bwxwork\b/i.test(navigator.userAgent);
}

// Only a route within the mobile approval module may survive an OAuth round trip.
function approvalDestination(path: unknown) {
  if (typeof path !== "string" || !/^\/approval(?:\/|\?|$)/.test(path)) return;
  const url = new URL(path, window.location.origin);
  if (
    url.origin !== window.location.origin ||
    !/^\/approval(?:\/|$)/.test(url.pathname) ||
    url.pathname + url.search !== path
  )
    return;
  return path;
}

function entry(path?: string) {
  return path
    ? "/login/wecom?" + new URLSearchParams({ returnTo: path })
    : "/login/wecom";
}

const returnKey = "hrm.wecom.return";

export function WeComButton() {
  const { t } = useTranslation("mobile");
  const navigate = useNavigate();
  const location = useLocation();
  return insideWeCom() ? (
    <Button
      type="button"
      variant="outline"
      className="w-full"
      onClick={() =>
        void navigate(entry(approvalDestination(location.state?.returnTo)))
      }
    >
      <LogIn />
      {t("wecomLogin.signIn")}
    </Button>
  ) : null;
}

function parseCallback(search: string) {
  const params = new URLSearchParams(search);
  const [state, ...otherStates] = params.getAll("state");
  const [code, ...otherCodes] = params.getAll("code");
  if (
    !state ||
    !code ||
    otherStates.length ||
    otherCodes.length ||
    !/^[a-f0-9]{64}$/.test(state) ||
    code.length > 512
  )
    return null;
  return { state, code };
}

export function WeComLogin({ callback = false }: { callback?: boolean }) {
  const auth = useAuth();
  const location = useLocation();
  const navigate = useNavigate();
  const { t } = useTranslation("mobile");
  const [error, setError] = useState<"limited" | "failed">();
  const [challenge, setChallenge] = useState<string>();
  const [params] = useState(() =>
    callback ? parseCallback(location.search) : null,
  );
  const [destination] = useState(() => {
    if (!callback)
      return approvalDestination(
        new URLSearchParams(location.search).get("returnTo"),
      );
    if (!params) return;
    const saved = sessionStorage.getItem(returnKey);
    if (saved?.startsWith(params.state + ":"))
      return approvalDestination(saved.slice(params.state.length + 1));
  });
  const inside = insideWeCom();
  const started = useRef(false);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    if (callback && location.search)
      void navigate(location.pathname, { replace: true });
    return () => {
      mounted.current = false;
    };
  }, [callback, location.pathname, location.search, navigate]);
  useEffect(() => {
    if (auth.loading || !inside || started.current) return;
    started.current = true;
    async function run() {
      if (callback) {
        if (!params) throw new Error();
        if (destination) sessionStorage.removeItem(returnKey);
        const result = await identityCompleteFederation(params);
        if (!mounted.current) return;
        if (result.status !== 200) throw new Error();
        if (result.data.mfaState) {
          setChallenge(result.data.mfaState);
          return;
        }
        if (!result.data.profile) throw new Error();
        // Load the new cookie through /me and the usual identity picker.
        window.location.replace(destination ?? "/home");
        return;
      }
      const response = await identityStartFederation({
        providerId: "managed:wecom",
        purpose: "login",
      });
      if (response.status !== 200) throw new Error();
      if (!mounted.current) return;
      const url = new URL(response.data.authorizationUrl);
      const state = url.searchParams.get("state");
      if (
        url.origin !== "https://open.weixin.qq.com" ||
        !state ||
        !/^[a-f0-9]{64}$/.test(state)
      )
        throw new Error();
      // Only clear the previous device user's session after a successful start.
      if (auth.profile || auth.loginOnly) await auth.signOut();
      sessionStorage.removeItem(returnKey);
      if (destination)
        sessionStorage.setItem(returnKey, state + ":" + destination);
      window.location.replace(url.href);
    }
    void run().catch(failed);
  }, [auth, callback, inside, params, destination]);
  function failed(cause?: unknown) {
    if (!mounted.current) return;
    setChallenge(undefined);
    setError(
      cause instanceof ApiError && cause.status === 429 ? "limited" : "failed",
    );
  }
  return (
    <main className="login-screen">
      <section className="login-form-side">
        <div className="login-form-wrap flex flex-col gap-4">
          <BrandMark />
          <h1>{t("wecomLogin.signIn")}</h1>
          {!inside ? (
            <p role="status">{t("wecomLogin.outside")}</p>
          ) : error ? (
            <>
              <p role="alert">
                {error === "limited"
                  ? t("admin:errors.rate_limited")
                  : t(
                      callback ? "wecomLogin.denied" : "wecomLogin.unavailable",
                    )}
              </p>
              <Button
                type="button"
                onClick={() => window.location.replace(entry(destination))}
              >
                <RefreshCw />
                {t("wecomLogin.retry")}
              </Button>
            </>
          ) : challenge ? (
            <LoginVerificationDialog
              onClose={failed}
              onVerify={async (factor) => {
                try {
                  const r = await identityCompleteFederationSecondFactor({
                    state: challenge,
                    ...factor,
                  });
                  if (r.status !== 200 || !r.data.profile) throw new Error();
                  if (mounted.current)
                    window.location.replace(destination ?? "/home");
                } catch (cause) {
                  failed(cause);
                }
              }}
            />
          ) : (
            <p role="status" className="flex items-center gap-2">
              <Spinner />
              {t("wecomLogin.pending")}
            </p>
          )}
          {(!inside || error) && (
            <Button
              type="button"
              variant="outline"
              onClick={() => void navigate("/login", { replace: true })}
            >
              <ArrowLeft />
              {t("wecomLogin.back")}
            </Button>
          )}
        </div>
      </section>
    </main>
  );
}
