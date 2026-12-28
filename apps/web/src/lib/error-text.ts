import { ApiError } from "@/api/client/request";
import type { TFunction } from "i18next";
import { i18n } from "@/i18n";
export function firstFormError(errors: object, path = ""): string | undefined {
  if ("message" in errors && typeof errors.message === "string")
    return path ? `${path} · ${errors.message}` : errors.message;
  if ("type" in errors && typeof errors.type === "string") return;
  for (const [key, value] of Object.entries(errors)) {
    if (value && typeof value === "object") {
      const message = firstFormError(
        value,
        key === "root" ? "" : path ? `${path}.${key}` : key,
      );
      if (message) return message;
    }
  }
}

export function importRowErrorText(
  message: string,
  labelKey: string,
  reasonPrefix: string,
  t: TFunction,
) {
  const [row, field, reason, ...constraint] = message.split(":");
  const reasonKey = reasonPrefix + reason;
  return t(labelKey, {
    row,
    field,
    reason:
      reasonPrefix && i18n.exists(reasonKey)
        ? t(reasonKey)
        : errorText(
            new ApiError("invalid", 400, {
              reason,
              field,
              constraint: constraint.join(":"),
            }),
            t,
          ),
  });
}

export function errorText(error: unknown, t: TFunction) {
  const code = error instanceof ApiError ? error.code : "internal";
  if (error instanceof ApiError && error.issue) {
    const { reason, field, constraint } = error.issue;
    for (const group of ["issue", "business"]) {
      const key = `admin:errors.${group}.${reason}`;
      if (i18n.exists(key)) {
        return t(key, {
          field: field || t("admin:errors.requestInput"),
          constraint: constraint ?? "",
        });
      }
    }
    if (/^[a-z][a-z0-9_.-]*$/i.test(reason)) {
      const reported = t("admin:errors.reportedCode", { code: reason });
      return error.reference
        ? t("admin:errors.withReference", {
            message: reported,
            reference: error.reference,
          })
        : reported;
    }
  }
  const modelIssue =
    /^(ai_model_incomplete|ai_model_type_unsupported)\.(deepseek|glm|bailian|legacy-embedding|custom(?:-[a-z0-9-]+)?)\.(models|default|workspace|assistant|knowledge|workflow|runtimeDesign|projectImport|eventTrigger|automation)$/.exec(
      code,
    );
  if (modelIssue) {
    const [, kind, profile, use] = modelIssue;
    return t(`governance:aiSettings.errors.${kind}`, {
      model: t(
        `governance:choices.${profile.startsWith("custom-") ? "custom" : profile}`,
      ),
      scene: t(
        use === "default"
          ? "governance:labels.aiModels_default"
          : use === "models"
            ? "governance:aiSettings.tabs.models"
            : `governance:labels.aiModels_route_${use}`,
      ),
    });
  }
  const messages: Record<string, string> = {
    ai_embedding_incomplete: "governance:aiSettings.errors.embeddingIncomplete",
    ai_embedding_model_required:
      "governance:aiSettings.errors.embeddingModelRequired",
    ai_model_protocol_mismatch: "governance:aiSettings.errors.protocolMismatch",
    ai_embedding_dashscope_invalid:
      "governance:aiSettings.errors.dashscopeInvalid",
    ai_agent_unbound: "runtime:ai.agentUnbound",
    ai_quota_exhausted: "runtime:ai.quotaExhausted",
    ai_model_image_unsupported:
      "governance:aiSettings.errors.ai_model_image_unsupported",
    ai_model_type_unsupported: "governance:aiSettings.errors.wrongType",
    unauthenticated: "admin:errors.unauthenticated",
    forbidden: "admin:errors.forbidden",
    not_found: "admin:errors.not_found",
    conflict: "admin:errors.conflict",
    unavailable: "admin:errors.unavailable",
    rate_limited: "admin:errors.rate_limited",
    internal: "admin:errors.internal",
  };
  const specific = `admin:errors.local.${code}`;
  if (i18n.exists(specific)) return t(specific);
  const business = `admin:errors.business.${code}`;
  if (i18n.exists(business))
    return t(business, {
      field: t("admin:errors.requestInput"),
      constraint: "",
    });
  if (code === "invalid") {
    const incomplete = t("admin:errors.missingReason");
    return error instanceof ApiError && error.reference
      ? t("admin:errors.withReference", {
          message: incomplete,
          reference: error.reference,
        })
      : incomplete;
  }
  if (Object.hasOwn(messages, code)) {
    if (code === "internal" && error instanceof ApiError && error.reference)
      return t("admin:errors.withReference", {
        message: t(messages.internal),
        reference: error.reference,
      });
    return t(messages[code]);
  }
  return /^[a-z][a-z0-9_.-]*$/i.test(code)
    ? t("admin:errors.reportedCode", { code })
    : t(messages.internal);
}
export function validationText(code: string | undefined, t: TFunction) {
  if (!code) return undefined;
  const messages: Record<string, string> = {
    required: t("admin:validation.required"),
    reason: t("admin:validation.reason"),
    note: t("admin:validation.note"),
    code: t("admin:validation.code"),
    username: t("admin:validation.username"),
    email: t("admin:validation.email"),
    port: t("admin:validation.port"),
    password: t("admin:validation.password"),
    departments: t("admin:validation.departments"),
  };
  if (messages[code]) return messages[code];
  if (/^[a-z][a-z0-9_.-]*$/i.test(code)) {
    const key = `admin:validation.${code}`;
    return i18n.exists(key) ? t(key) : t("admin:errors.reportedCode", { code });
  }
  return code;
}
