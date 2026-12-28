import { Alert } from "@/components/ui/alert";
import { Spinner } from "@/components/ui/spinner";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Trash2, X } from "lucide-react";
import { ApiError } from "@/api/client/request";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { ErrorBanner } from "@/components/shared/feedback";

export function ArchivedTaskDeleteButton({
  title,
  disabled,
  onDelete,
}: {
  title: string;
  disabled: boolean;
  onDelete: () => Promise<void>;
}) {
  const { t } = useTranslation(["ai", "common"]);
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);

  async function confirmDelete() {
    if (pending || disabled) return;
    setPending(true);
    setError(null);
    try {
      await onDelete();
      setOpen(false);
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  }

  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return;
        if (next) setError(null);
        setOpen(next);
      }}
    >
      <AlertDialogTrigger
        render={<Button type="button" variant="ghost" size="icon-xs" />}
        aria-label={t("tasks.deleteTask", { title })}
        title={t("common:actions.delete")}
        disabled={disabled}
      >
        <Trash2 size={13} aria-hidden="true" />
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("tasks.deleteTitle")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t("tasks.deleteDescription", { title })}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {error instanceof ApiError && error.code === "conflict" ? (
          <Alert variant="destructive" className="text-sm text-destructive">
            {t("tasks.deleteBusy")}
          </Alert>
        ) : (
          !!error && <ErrorBanner error={error} />
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>
            <X aria-hidden="true" />
            {t("common:actions.cancel")}
          </AlertDialogCancel>
          <AlertDialogAction
            type="button"
            variant="destructive"
            disabled={pending || disabled}
            onClick={() => void confirmDelete()}
          >
            {pending ? (
              <Spinner
                className="animate-spin motion-reduce:animate-none"
                aria-hidden="true"
              />
            ) : (
              <Trash2 aria-hidden="true" />
            )}
            {t("common:actions.delete")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
