import { useTranslation } from "react-i18next";
import { AlertCircle, Check, X } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText } from "@/lib/error-text";

export function ErrorBanner({
  error,
  onRetry,
}: {
  error: unknown;
  onRetry?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Alert className="admin-error" variant="destructive">
      <AlertCircle size={17} />
      <span>{errorText(error, t)}</span>
      {onRetry && (
        <Button variant="ghost" onClick={onRetry}>
          {t("admin:feedback.retry")}
        </Button>
      )}
    </Alert>
  );
}
export function SuccessNotice({
  message,
  onClose,
}: {
  message: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Alert className="admin-toast w-auto" role="status">
      <Check size={17} />
      {message}
      <Button
        variant="ghost"
        onClick={onClose}
        aria-label={t("admin:actions.close")}
      >
        <X size={15} />
      </Button>
    </Alert>
  );
}
export function Loading() {
  const { t } = useTranslation();
  return (
    <div className="admin-loading" role="status">
      <Spinner aria-hidden className="size-[22px] animate-spin" />
      {t("admin:feedback.loading")}
    </div>
  );
}
