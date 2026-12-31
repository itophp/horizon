import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  CheckCircle2,
  ClipboardPenLine,
  Languages,
  LoaderCircle,
  RefreshCw,
  Send,
  ShieldCheck,
} from "lucide-react";
import { ApiError } from "@/api/client/request";
import { capabilityInvokeAnonymous } from "@/api/generated/baseline";
import { ErrorBanner } from "@/components/shared/feedback";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { changeLanguage } from "@/i18n";
import { formSchema, group, type Group, type Profile } from "./contract";
import { RegistrationGroup } from "./registration";

const fieldsResult = z.object({ groups: z.array(group) });
const receipt = z.object({ submitted: z.literal(true) });
const linkKey = "hr.onboarding.supplement";

// Bind a single scan to its cleaned history entry. A new visit to the bare
// route must never pick up a previous employee's link.
function restoredToken(entryKey: string) {
  try {
    const saved = window.sessionStorage.getItem(linkKey);
    const prefix = `${entryKey}:`;
    return saved?.startsWith(prefix) ? saved.slice(prefix.length) : "";
  } catch {
    return "";
  }
}

function rememberToken(entryKey: string, token: string) {
  try {
    if (token) window.sessionStorage.setItem(linkKey, `${entryKey}:${token}`);
    else window.sessionStorage.removeItem(linkKey);
  } catch {
    // A webview that blocks tab storage can still use the original scan.
  }
}

// Some phone webviews expose getRandomValues without randomUUID.
function submissionKey() {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join(
    "",
  );
  return [
    hex.slice(0, 8),
    hex.slice(8, 12),
    hex.slice(12, 16),
    hex.slice(16, 20),
    hex.slice(20),
  ].join("-");
}

function completed(
  response: Awaited<ReturnType<typeof capabilityInvokeAnonymous>>,
) {
  if (response.status !== 200)
    throw new ApiError(
      response.data.code,
      response.status,
      response.data.issue,
    );
  if (response.data.status !== "succeeded")
    throw ApiError.fromResult(response.data, response.headers);
  return response.data;
}

function filledFields(profile: Profile) {
  const patch: Profile = {};
  for (const [key, value] of Object.entries(profile)) {
    if (Array.isArray(value)) {
      const rows = value
        .map((row) =>
          Object.fromEntries(
            Object.entries(row).filter(
              ([, item]) => typeof item !== "string" || item.trim(),
            ),
          ),
        )
        .filter((row) =>
          Object.values(row).some((item) => typeof item === "string"),
        );
      if (rows.length) patch[key] = rows;
    } else if (typeof value === "string" && value.trim()) {
      patch[key] = value.trim();
    }
  }
  return patch;
}

function SupplementForm({
  token,
  groups,
  onComplete,
}: {
  token: string;
  groups: Group[];
  onComplete: (status: "success" | "expired" | "changed") => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    defaultValues: { profile: {} },
    resolver: zodResolver(formSchema),
  });
  const profile = useWatch({ control: form.control, name: "profile" });
  const busy = form.formState.isSubmitting;
  const [error, setError] = useState<unknown>();
  const attempt = useRef<{ payload: string; key: string } | null>(null);
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);

  async function submit({ profile }: { profile: Profile }) {
    if (pending.current) return;
    const patch = filledFields(profile);
    if (!Object.keys(patch).length) {
      form.setError("root", { type: "required" });
      return;
    }
    const controller = new AbortController();
    pending.current = controller;
    setError(undefined);
    try {
      const payload = JSON.stringify(patch);
      if (attempt.current?.payload !== payload)
        attempt.current = { payload, key: submissionKey() };
      const response = await capabilityInvokeAnonymous(
        "hr.onboarding.supplement",
        { version: "1.0.0", input: { token, profile: patch } },
        {
          headers: { "Idempotency-Key": attempt.current.key },
          signal: controller.signal,
          cache: "no-store",
        },
      );
      if (controller.signal.aborted) return;
      const result = completed(response);
      if (!result.replayed || result.data != null) receipt.parse(result.data);
      onComplete("success");
    } catch (cause) {
      if (controller.signal.aborted) return;
      if (cause instanceof ApiError) {
        if (cause.code === "not_found") return onComplete("expired");
        if (cause.code === "conflict") return onComplete("changed");
      }
      setError(cause);
    } finally {
      pending.current = null;
    }
  }

  return (
    <form
      autoComplete="off"
      className="grid min-w-0 gap-4 [&_.editor-field>label]:text-sm! [&_input]:min-h-11 [&_input]:text-base! [&_textarea]:text-base! [&_[data-slot=button]]:min-h-11"
      onSubmit={(event) => void form.handleSubmit(submit)(event)}
    >
      <p className="text-sm leading-6 text-muted-foreground">
        {t("supplement.mobile.intro")}
      </p>
      {groups.map((section) => (
        <Card key={section.key} className="min-w-0 px-4 sm:px-6">
          <RegistrationGroup
            group={section}
            profile={profile}
            disabled={busy}
            update={(next) => {
              setError(undefined);
              form.clearErrors("root");
              form.setValue("profile", next);
            }}
          />
        </Card>
      ))}
      <div className="grid gap-3">
        <p className="flex items-start gap-2 text-sm leading-5 text-muted-foreground">
          <ShieldCheck aria-hidden className="size-5 shrink-0" />
          {t("supplement.mobile.notice")}
        </p>
        {form.formState.errors.root && (
          <Alert variant="destructive">{t("supplement.mobile.required")}</Alert>
        )}
        {!!error && <ErrorBanner error={error} />}
        <Button type="submit" disabled={busy} aria-busy={busy}>
          {busy ? (
            <LoaderCircle className="motion-safe:animate-spin" />
          ) : (
            <Send />
          )}
          {t(
            busy ? "supplement.mobile.submitting" : "supplement.mobile.submit",
          )}
        </Button>
      </div>
    </form>
  );
}

export function EmployeeSupplementPage() {
  const { t, i18n } = useTranslation("hr");
  const location = useLocation();
  const { pathname, hash, search } = location;
  const navigate = useNavigate();
  const [entry, setEntry] = useState(location);
  const [token, setToken] = useState(() =>
    hash || search ? hash.slice(1) : restoredToken(location.key),
  );
  const [status, setStatus] = useState<"success" | "expired" | "changed">();
  const [groups, setGroups] = useState<Group[]>();
  const [error, setError] = useState<unknown>();
  const [retry, setRetry] = useState(0);
  const valid = /^[0-9a-f]{64}$/.test(token);
  // Native fragment navigations can reuse the same history key. Reset the
  // form before rendering any new scan, including in embedded phone browsers.
  if (entry !== location) {
    setEntry(location);
    // Only our own fragment removal should retain the form in memory.
    if (hash || search || !entry.hash) {
      setToken(hash.slice(1));
      setStatus(undefined);
      setError(undefined);
      setGroups(undefined);
      setRetry((n) => n + 1);
    }
  }
  // Wait for the parent router to subscribe to history before replacing it.
  useEffect(() => {
    if (hash || search) {
      rememberToken(location.key, "");
      void navigate(pathname, { replace: true });
    } else {
      rememberToken(location.key, valid ? token : "");
    }
  }, [hash, search, navigate, pathname, location.key, token, valid]);
  useEffect(() => {
    document.title = t("supplement.mobile.title");
  }, [t]);

  // Keep the bearer token and employee details out of shared query caches.
  useEffect(() => {
    if (!valid) return;
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const response = await capabilityInvokeAnonymous(
          "hr.onboarding.supplementFields",
          { version: "1.0.0", input: { token } },
          { signal, cache: "no-store" },
        );
        if (!signal.aborted)
          setGroups(fieldsResult.parse(completed(response).data).groups);
      } catch (cause) {
        if (signal.aborted) return;
        if (cause instanceof ApiError && cause.code === "not_found") {
          setToken("");
          return;
        }
        setError(cause);
      }
    }
    void load();
    return () => controller.abort();
  }, [token, valid, retry]);

  return (
    <main className="mx-auto grid min-h-dvh w-full max-w-3xl content-start gap-4 px-4 pt-6 pb-[calc(1.5rem+env(safe-area-inset-bottom))] sm:px-6 sm:pt-10">
      <header className="flex items-center justify-between gap-3">
        <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight">
          <ClipboardPenLine aria-hidden className="size-6 shrink-0" />
          {t("supplement.mobile.title")}
        </h1>
        <Button
          variant="ghost"
          className="min-h-11"
          type="button"
          onClick={() =>
            void changeLanguage(
              i18n.resolvedLanguage === "zh-CN" ? "en" : "zh-CN",
              false,
            )
          }
        >
          <Languages />
          {t("supplement.mobile.language")}
        </Button>
      </header>
      {status === "success" ? (
        <Card
          role="status"
          className="items-center gap-3 px-4 py-8 text-center"
        >
          <CheckCircle2 aria-hidden className="size-9 text-primary" />
          <h2 className="text-lg font-semibold">
            {t("supplement.mobile.success")}
          </h2>
          <p className="text-muted-foreground">
            {t("supplement.mobile.received")}
          </p>
        </Card>
      ) : !valid ? (
        <Alert variant="destructive">
          {t(
            status === "changed"
              ? "supplement.mobile.changed"
              : "supplement.mobile.expired",
          )}
        </Alert>
      ) : error ? (
        <>
          <ErrorBanner error={error} />
          <Button
            type="button"
            variant="outline"
            className="min-h-11"
            onClick={() => {
              setError(undefined);
              setRetry((n) => n + 1);
            }}
          >
            <RefreshCw />
            {t("supplement.mobile.retry")}
          </Button>
        </>
      ) : !groups ? (
        <p
          role="status"
          className="flex items-center gap-2 text-sm text-muted-foreground"
        >
          <LoaderCircle className="size-4 motion-safe:animate-spin" />
          {t("supplement.mobile.loading")}
        </p>
      ) : !groups.length ? (
        <p role="status" className="text-sm">
          {t("supplement.mobile.empty")}
        </p>
      ) : (
        <SupplementForm
          groups={groups}
          token={token}
          onComplete={(next) => {
            setToken("");
            setStatus(next);
          }}
        />
      )}
    </main>
  );
}
