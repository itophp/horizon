import type { ReactNode } from "react";
import { useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import type { IAMSubaccount } from "@/api/types";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Textarea } from "@/components/ui/textarea";
import {
  iamSubaccountKeyRegister,
  iamSubaccountSave,
} from "@/lib/capabilities";
import {
  SubaccountFormDialog as FormDialog,
  SubaccountFormFooter,
  useSubaccountSubmit,
} from "./subaccount-form-dialog";
import { SubaccountKeyGenerator } from "./subaccount-key-generator";

const label = "admin:subaccounts";

function isPublicKeyPEM(value: string) {
  const pem = value.trim();
  return (
    pem.startsWith("-----BEGIN PUBLIC KEY-----") &&
    pem.endsWith("-----END PUBLIC KEY-----") &&
    !pem.includes("PRIVATE KEY")
  );
}

export function SubaccountEditor({
  account,
  eligible,
  onClose,
  onSaved,
}: {
  account?: IAMSubaccount;
  eligible: { ref: string; title: string }[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const { t } = useTranslation();
  const form = useForm({
    defaultValues: {
      name: account?.name ?? "",
      mode: account?.mode ?? ("selected" as const),
      capabilities: account?.capabilities ?? [],
      password: "",
    },
  });
  const { error, submit } = useSubaccountSubmit(onSaved);
  const mode = useWatch({ control: form.control, name: "mode" });
  const selected = useWatch({ control: form.control, name: "capabilities" });
  const expands =
    account &&
    ((mode === "inherit" && account.mode !== "inherit") ||
      (account.mode === "selected" &&
        selected.some((ref) => !account.capabilities.includes(ref))));
  const busy = form.formState.isSubmitting;
  return (
    <FormDialog
      title={t(account ? `${label}.edit` : `${label}.create`)}
      description={t(`${label}.scopeHelp`)}
      busy={busy}
      error={error}
      onClose={onClose}
    >
      <form
        className="entity-form"
        onSubmit={form.handleSubmit(
          async ({ name, mode, capabilities, password }) => {
            const value = {
              id: account?.id,
              name,
              mode,
              capabilities: mode === "selected" ? capabilities : [],
              password: expands && password ? password : undefined,
            };
            await submit(value, (key, signal) =>
              iamSubaccountSave(value, key, signal),
            );
            form.resetField("password");
          },
        )}
      >
        <label className="form-field">
          <span>{t(`${label}.name`)}</span>
          <Input required {...form.register("name")} />
        </label>
        <fieldset className="grid gap-2">
          <legend>{t(`${label}.mode`)}</legend>
          <RadioGroup
            value={mode}
            aria-label={t(`${label}.mode`)}
            onValueChange={(value) => {
              if (value === "selected" || value === "inherit")
                form.setValue("mode", value);
            }}
          >
            <label className="flex items-center gap-2">
              <RadioGroupItem
                value="selected"
                aria-label={t(`${label}.selected`)}
              />{" "}
              {t(`${label}.selected`)}
            </label>
            <label className="flex items-center gap-2">
              <RadioGroupItem
                value="inherit"
                aria-label={t(`${label}.inherit`)}
              />{" "}
              {t(`${label}.inherit`)}
            </label>
          </RadioGroup>
        </fieldset>
        {mode === "selected" && (
          <fieldset className="grid gap-2">
            <legend>{t(`${label}.capabilities`)}</legend>
            {eligible.length === 0 && (
              <p className="text-sm text-muted-foreground">
                {t(`${label}.noEligible`)}
              </p>
            )}
            {eligible.map(({ ref, title }) => (
              <label key={ref} className="flex items-center gap-2">
                <Checkbox
                  checked={selected.includes(ref)}
                  onCheckedChange={(checked) =>
                    form.setValue(
                      "capabilities",
                      checked === true
                        ? [...selected, ref]
                        : selected.filter((item) => item !== ref),
                    )
                  }
                />
                <span>
                  {title} <span className="text-muted-foreground">{ref}</span>
                </span>
              </label>
            ))}
            {selected
              .filter((ref) => !eligible.some((item) => item.ref === ref))
              .map((ref) => (
                <label key={ref} className="flex items-center gap-2">
                  <Checkbox
                    checked
                    onCheckedChange={() =>
                      form.setValue(
                        "capabilities",
                        selected.filter((item) => item !== ref),
                      )
                    }
                  />
                  <span>{t(`${label}.unavailable`, { ref })}</span>
                </label>
              ))}
          </fieldset>
        )}
        {expands && (
          <SubaccountPassword>
            {
              <Input
                type="password"
                autoComplete="current-password"
                maxLength={128}
                {...form.register("password")}
              />
            }
          </SubaccountPassword>
        )}
        <SubaccountFormFooter busy={busy} close={onClose} />
      </form>
    </FormDialog>
  );
}

function SubaccountPassword({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  return (
    <label className="form-field">
      <span>{t("admin:login.password")}</span>
      {children}
      <small>{t(`${label}.reauthHelp`)}</small>
    </label>
  );
}

export function SubaccountKeyEditor({
  id,
  onClose,
  onSaved,
}: {
  id: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { t } = useTranslation();
  const form = useForm({
    defaultValues: {
      source: "",
      publicKey: "",
      expiry: "default",
      date: "",
      password: "",
    },
  });
  const expiry = useWatch({ control: form.control, name: "expiry" });
  const currentPublicKey = useWatch({
    control: form.control,
    name: "publicKey",
  });
  const { error, submit } = useSubaccountSubmit(onSaved);
  const busy = form.formState.isSubmitting;
  return (
    <FormDialog
      title={t(`${label}.addKey`)}
      description={t(`${label}.publicKeyHelp`)}
      busy={busy}
      error={error}
      onClose={onClose}
    >
      <form
        className="entity-form"
        onSubmit={form.handleSubmit(
          async ({ source, publicKey, expiry, date, password }) => {
            if (!isPublicKeyPEM(publicKey)) {
              form.setError("publicKey", {
                message: t("admin:errors.issue.subaccountPublicKey"),
              });
              return;
            }
            const dateValue = expiry === "custom" ? new Date(date) : undefined;
            if (dateValue && !Number.isFinite(dateValue.getTime())) {
              form.setError("date", { message: t(`${label}.invalidDate`) });
              return;
            }
            const value = {
              id,
              source,
              publicKey,
              expiresAt: dateValue?.toISOString(),
              neverExpires: expiry === "never",
              password: password || undefined,
            };
            await submit(value, (key, signal) =>
              iamSubaccountKeyRegister(value, key, signal),
            );
            form.resetField("password");
          },
        )}
      >
        <label className="form-field">
          <span>{t(`${label}.source`)}</span>
          <Input required {...form.register("source")} />
        </label>
        <SubaccountKeyGenerator
          publicKey={currentPublicKey}
          disabled={busy}
          onGenerated={(publicKey) => {
            form.setValue("publicKey", publicKey, { shouldDirty: true });
            form.clearErrors("publicKey");
          }}
        />
        <label className="form-field">
          <span>{t(`${label}.publicKey`)}</span>
          <Textarea
            required
            spellCheck={false}
            rows={5}
            {...form.register("publicKey")}
          />
          {form.formState.errors.publicKey && (
            <small>{form.formState.errors.publicKey.message}</small>
          )}
        </label>
        <label className="form-field">
          <span>{t(`${label}.importKey`)}</span>
          <Input
            type="file"
            accept=".pem,.pub"
            onChange={async (event) => {
              const file = event.currentTarget.files?.[0];
              event.currentTarget.value = "";
              if (!file) return;
              try {
                const value = await file.text();
                if (!isPublicKeyPEM(value)) {
                  form.setError("publicKey", {
                    message: t("admin:errors.issue.subaccountPublicKey"),
                  });
                  return;
                }
                form.setValue("publicKey", value);
                form.clearErrors("publicKey");
              } catch {
                form.setError("publicKey", {
                  message: t(`${label}.keyReadError`),
                });
              }
            }}
          />
        </label>
        <fieldset className="grid gap-2">
          <legend>{t(`${label}.expiresAt`)}</legend>
          <RadioGroup
            value={expiry}
            aria-label={t(`${label}.expiresAt`)}
            onValueChange={(value) => {
              if (typeof value === "string") form.setValue("expiry", value);
            }}
          >
            <label className="flex items-center gap-2">
              <RadioGroupItem
                value="default"
                aria-label={t(`${label}.defaultExpiry`)}
              />{" "}
              {t(`${label}.defaultExpiry`)}
            </label>
            <label className="flex items-center gap-2">
              <RadioGroupItem
                value="custom"
                aria-label={t(`${label}.customExpiry`)}
              />{" "}
              {t(`${label}.customExpiry`)}
            </label>
            <label className="flex items-center gap-2">
              <RadioGroupItem
                value="never"
                aria-label={t(`${label}.neverExpires`)}
              />{" "}
              {t(`${label}.neverExpires`)}
            </label>
          </RadioGroup>
        </fieldset>
        {expiry === "custom" && (
          <label className="form-field">
            <span>{t(`${label}.expiryLocal`)}</span>
            <Input type="datetime-local" required {...form.register("date")} />
            {form.formState.errors.date && (
              <small>{form.formState.errors.date.message}</small>
            )}
          </label>
        )}
        <SubaccountPassword>
          <Input
            type="password"
            autoComplete="current-password"
            maxLength={128}
            {...form.register("password")}
          />
        </SubaccountPassword>
        <SubaccountFormFooter busy={busy} close={onClose} />
      </form>
    </FormDialog>
  );
}

export function SubaccountConfirm({
  title,
  description,
  onClose,
  onConfirm,
  onSaved,
}: {
  title: string;
  description: string;
  onClose: () => void;
  onConfirm: (key: string, signal: AbortSignal) => Promise<unknown>;
  onSaved: () => void;
}) {
  const form = useForm();
  const { error, submit } = useSubaccountSubmit(onSaved);
  const busy = form.formState.isSubmitting;
  return (
    <FormDialog
      title={title}
      description={description}
      busy={busy}
      error={error}
      onClose={onClose}
    >
      <form
        className="entity-form"
        onSubmit={form.handleSubmit(() => submit(title, onConfirm))}
      >
        <SubaccountFormFooter busy={busy} close={onClose} />
      </form>
    </FormDialog>
  );
}
