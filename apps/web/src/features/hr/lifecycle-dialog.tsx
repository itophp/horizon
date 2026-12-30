import { useState, type ReactNode, type FormEventHandler } from "react";
import { useTranslation } from "react-i18next";
import { Check, LoaderCircle, Undo2, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/alert";
import { EditorDialog, ErrorBanner } from "@/features/identity/shared";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import type { Actions } from "./runtime";

export function DirectoryField({
  label,
  api,
  source,
  id,
  onChange,
  required,
  invalid,
}: {
  label: string;
  api: Actions;
  source: Parameters<Actions["directory"]>[0];
  id: number;
  onChange: (id: number) => void;
  required?: boolean;
  invalid?: boolean;
}) {
  const { t } = useTranslation("hr");
  return (
    <div className="grid min-w-0 content-start gap-1.5">
      <span className="text-sm font-medium">{label}</span>
      <DirectoryReference
        label={label}
        source={api.directory(source)}
        id={id}
        onChange={onChange}
        disabled={!!api.busy}
        showClear={!required}
      />
      {invalid && (
        <p className="text-sm text-destructive" role="alert">
          {t("admin:validation.required")}
        </p>
      )}
    </div>
  );
}

export function LifecycleDialog({
  title,
  description,
  action,
  api,
  dirty,
  stale,
  danger,
  wide,
  children,
  secondary,
  blocked,
  close,
  submit,
}: {
  title: string;
  description: string;
  action: string;
  api: Actions;
  dirty: boolean;
  stale: boolean;
  danger?: boolean;
  wide?: boolean;
  children?: ReactNode;
  secondary?: ReactNode;
  blocked?: boolean;
  close: () => void;
  submit: FormEventHandler<HTMLFormElement>;
}) {
  const { t } = useTranslation("hr");
  const [discard, setDiscard] = useState(false);
  function dismiss() {
    if (api.busy) return;
    if (dirty) setDiscard(true);
    else close();
  }
  return (
    <EditorDialog
      open
      title={title}
      description={description}
      wide={wide}
      onOpenChange={(next) => {
        if (!next) dismiss();
      }}
    >
      <form
        className="grid min-w-0 gap-4"
        noValidate
        onSubmit={(event) => {
          if (stale || discard || api.busy || blocked) event.preventDefault();
          else submit(event);
        }}
      >
        <fieldset
          disabled={!!api.busy || discard}
          className="grid min-w-0 gap-4"
        >
          {children}
        </fieldset>
        {stale && <Alert variant="destructive">{t("stale")}</Alert>}
        {!!api.error && <ErrorBanner error={api.error} />}
        {discard ? (
          <>
            <p role="alert" className="text-sm">
              {t("lifecycle.discardHint")}
            </p>
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => setDiscard(false)}
              >
                <Undo2 />
                {t("lifecycle.resume")}
              </Button>
              <Button type="button" variant="destructive" onClick={close}>
                <X />
                {t("discard")}
              </Button>
            </div>
          </>
        ) : (
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={dismiss}
              disabled={!!api.busy}
            >
              <X />
              {t("back")}
            </Button>
            {secondary}
            <Button
              type="submit"
              variant={danger ? "destructive" : "default"}
              disabled={!!api.busy || stale || blocked}
            >
              {api.busy ? <LoaderCircle className="animate-spin" /> : <Check />}
              {action}
            </Button>
          </div>
        )}
      </form>
    </EditorDialog>
  );
}
