import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Check, X } from "lucide-react";
import { ApiError } from "@/api/client/request";
import type { LoginRequestBody } from "@/api/generated/models";
import { Button } from "@/components/ui/button";
import { FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { ErrorBanner } from "@/components/shared/feedback";
import { EditorDialog } from "@/components/shared/editor-dialog";

const schema = z.object({
  code: z
    .string()
    .trim()
    .regex(/^(?:[0-9]{6}|[0-9a-f]{32})$/),
});

export function LoginVerificationDialog({
  onClose,
  onVerify,
}: {
  onClose: () => void;
  onVerify: (
    factor: Pick<LoginRequestBody, "mfaCode" | "recoveryCode">,
  ) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [error, setError] = useState<unknown>(null);
  const submitting = useRef(false);
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { code: "" },
  });
  return (
    <EditorDialog
      open
      onOpenChange={(open) => {
        if (!open && !submitting.current) onClose();
      }}
      title={t("admin:login.secondFactor")}
      description={t("admin:login.secondFactorHelp")}
    >
      <form
        className="entity-form"
        noValidate
        onSubmit={(event) => {
          void form.handleSubmit(async ({ code }) => {
            if (submitting.current) return;
            submitting.current = true;
            setError(null);
            try {
              await onVerify(
                code.length === 6 ? { mfaCode: code } : { recoveryCode: code },
              );
            } catch (cause) {
              setError(cause);
              form.resetField("code");
              form.setFocus("code");
            } finally {
              submitting.current = false;
            }
          })(event);
        }}
      >
        {error instanceof ApiError && error.status === 401 ? (
          <FieldError>{t("admin:login.secondFactorFailed")}</FieldError>
        ) : (
          !!error && <ErrorBanner error={error} />
        )}
        <label className="form-field">
          <span>{t("admin:login.secondFactorCode")}</span>
          <Input
            autoComplete="one-time-code"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={32}
            aria-invalid={!!form.formState.errors.code}
            aria-describedby={
              form.formState.errors.code
                ? "login-verification-error"
                : undefined
            }
            {...form.register("code")}
          />
        </label>
        {form.formState.errors.code && (
          <FieldError id="login-verification-error">
            {t("admin:login.secondFactorInvalid")}
          </FieldError>
        )}
        <div className="form-actions">
          <Button
            type="button"
            variant="outline"
            disabled={form.formState.isSubmitting}
            onClick={onClose}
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
            {t("admin:security.confirm")}
          </Button>
        </div>
      </form>
    </EditorDialog>
  );
}
