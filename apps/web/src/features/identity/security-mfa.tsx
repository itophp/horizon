import { FieldError } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Check, KeyRound, RefreshCw, ShieldOff, X } from "lucide-react";
import {
  identityMfaStatus,
  identityMfaEnroll,
  identityMfaActivate,
  identityMfaActivateReplacement,
  identityMfaReplace,
  identityMfaDisable,
  identityMfaReauthenticate,
  identityMfaRenewRecoveryCodes,
} from "@/lib/capabilities";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { ErrorBanner, Loading } from "./shared";
import { SecurityConfirm } from "./security-confirm";

const schema = z.object({ code: z.string().regex(/^[0-9]{6}$/) });

export function SecurityMFA({ queryKey }: { queryKey: readonly unknown[] }) {
  const { t } = useTranslation();
  const status = useQuery({
    queryKey: [...queryKey, "mfa"],
    queryFn: identityMfaStatus,
    retry: false,
  });
  const [enrolling, setEnrolling] = useState(false);
  const [manage, setManage] = useState<
    "disable" | "renewRecoveryCodes" | "replace"
  >();
  const [enrollment, setEnrollment] = useState<{
    qrCode: string;
    replacement: boolean;
  }>();
  const [codes, setCodes] = useState<string[]>();
  const [error, setError] = useState<unknown>(null);
  const key = useRef(crypto.randomUUID());
  const submitting = useRef(false);
  const operation = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    operation.current = controller;
    return () => controller.abort();
  }, []);
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { code: "" },
  });
  async function showEnrollment(
    uri: string,
    replacement: boolean,
    signal: AbortSignal,
  ) {
    if (signal.aborted) return;
    const { toString } = await import("qrcode");
    const svg = await toString(uri, { type: "svg", margin: 4 });
    if (signal.aborted) return;
    key.current = crypto.randomUUID();
    setEnrollment({
      qrCode: `data:image/svg+xml,${encodeURIComponent(svg)}`,
      replacement,
    });
  }
  if (status.isPending) return <Loading />;
  if (status.error)
    return (
      <ErrorBanner error={status.error} onRetry={() => void status.refetch()} />
    );
  return (
    <Card
      render={<section />}
      variant="flush"
      className="flex flex-col gap-3 p-4"
    >
      <h2 className="text-base font-semibold">
        {t("admin:security.authenticator")}
      </h2>
      {!!error && <ErrorBanner error={error} />}
      {codes ? (
        <>
          <p role="status">{t("admin:security.recoveryOnce")}</p>
          <ul className="grid gap-2 sm:grid-cols-2">
            {codes.map((code) => (
              <li key={code}>
                <code className="break-all select-all">{code}</code>
              </li>
            ))}
          </ul>
          <Button
            className="self-start"
            type="button"
            onClick={() => setCodes(undefined)}
          >
            <Check />
            {t("admin:security.savedCodes")}
          </Button>
        </>
      ) : enrollment ? (
        <form
          className="entity-form max-w-lg"
          noValidate
          onSubmit={(event) => {
            void form.handleSubmit(async ({ code }) => {
              if (submitting.current) return;
              submitting.current = true;
              setError(null);
              const signal = operation.current!.signal;
              try {
                const activate = enrollment.replacement
                  ? identityMfaActivateReplacement
                  : identityMfaActivate;
                const response = await activate({ code }, key.current, signal);
                if (signal.aborted) return;
                setEnrollment(undefined);
                form.reset();
                setCodes(response.data.recoveryCodes);
                await status.refetch();
              } catch (cause) {
                if (signal.aborted) return;
                setError(cause);
                key.current = crypto.randomUUID();
              } finally {
                submitting.current = false;
              }
            })(event);
          }}
        >
          <p>{t("admin:security.enrollmentHelp")}</p>
          <img
            className="h-auto w-56 max-w-full rounded-md"
            width={224}
            height={224}
            src={enrollment.qrCode}
            alt={t("admin:security.enrollmentQrCode")}
          />
          <label className="form-field">
            <span>{t("admin:security.authenticatorCode")}</span>
            <Input
              autoComplete="one-time-code"
              inputMode="numeric"
              maxLength={6}
              aria-invalid={!!form.formState.errors.code}
              {...form.register("code")}
            />
          </label>
          {form.formState.errors.code && (
            <FieldError>{t("admin:login.secondFactorInvalid")}</FieldError>
          )}
          <div className="form-actions">
            <Button
              type="button"
              variant="outline"
              disabled={form.formState.isSubmitting}
              onClick={() => {
                setEnrollment(undefined);
                setError(null);
                form.reset();
              }}
            >
              <X />
              {t("admin:actions.cancel")}
            </Button>
            <Button type="submit" disabled={form.formState.isSubmitting}>
              {form.formState.isSubmitting ? (
                <Spinner aria-hidden className="animate-spin" />
              ) : (
                <Check />
              )}
              {t("admin:security.activate")}
            </Button>
          </div>
        </form>
      ) : (
        <>
          <p role="status">
            {t(
              status.data?.data.enabled
                ? "admin:security.mfaEnabled"
                : "admin:security.mfaDisabled",
              { count: status.data?.data.recoveryRemaining ?? 0 },
            )}
          </p>
          {!status.data?.data.enabled && (
            <Button
              className="self-start"
              type="button"
              onClick={() => setEnrolling(true)}
            >
              <KeyRound />
              {t("admin:security.enroll")}
            </Button>
          )}
          {status.data?.data.enabled && (
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => setManage("replace")}
              >
                <KeyRound />
                {t("admin:security.replaceAuthenticator")}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => setManage("renewRecoveryCodes")}
              >
                <RefreshCw />
                {t("admin:security.renewRecovery")}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => setManage("disable")}
              >
                <ShieldOff />
                {t("admin:security.disableAuthenticator")}
              </Button>
            </div>
          )}
        </>
      )}
      {enrolling && (
        <SecurityConfirm
          title={t("admin:security.enroll")}
          description={t("admin:security.enrollmentConfirm")}
          onClose={() => setEnrolling(false)}
          onConfirm={async (password, operationKey, signal) => {
            const response = await identityMfaEnroll(
              { password },
              operationKey,
              signal,
            );
            await showEnrollment(response.data.uri, false, signal);
          }}
        />
      )}
      {manage && (
        <SecurityConfirm
          requireFactor
          title={t(
            manage === "disable"
              ? "admin:security.disableAuthenticator"
              : manage === "replace"
                ? "admin:security.replaceAuthenticator"
                : "admin:security.renewRecovery",
          )}
          description={t("admin:security.confirmFactors")}
          onClose={() => setManage(undefined)}
          onConfirm={async (password, operationKey, signal, factor) => {
            const proof = await identityMfaReauthenticate(
              {
                password,
                operation: manage,
                ...(factor.length === 6
                  ? { code: factor }
                  : { recoveryCode: factor }),
              },
              signal,
            );
            if (signal.aborted) return;
            if (manage === "replace") {
              const result = await identityMfaReplace(
                { proof: proof.data.proof },
                operationKey,
                signal,
              );
              await showEnrollment(result.data.uri, true, signal);
              return;
            }
            const execute =
              manage === "disable"
                ? identityMfaDisable
                : identityMfaRenewRecoveryCodes;
            const response = await execute(
              { proof: proof.data.proof },
              operationKey,
              signal,
            );
            if (signal.aborted) return;
            if (response.data.recoveryCodes.length)
              setCodes(response.data.recoveryCodes);
            await status.refetch();
          }}
        />
      )}
    </Card>
  );
}
