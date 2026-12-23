import { useRef } from "react";
import { invokeCapability } from "@/lib/capabilities";
import type { ApplicationRuntimeAiFeedbackRecordInput } from "@/api/generated/capability-ai-observations";
import type { RuntimeAIFieldSuggestion } from "@/api/generated/runtime";

type Feedback = ApplicationRuntimeAiFeedbackRecordInput;

export type AISuggestionApplication = {
  suggestion: RuntimeAIFieldSuggestion;
  previous: unknown;
  applied: unknown;
};

export function recordAIFeedback(input: Feedback, stableKey?: string) {
  return invokeCapability(
    "application.runtime.ai.feedback.record",
    input,
    stableKey ?? crypto.randomUUID(),
    "1.0.0",
  );
}

export function observeAIResult(
  invocationId: string | undefined,
  signal: "displayed" | "regenerated",
  recordId?: number,
) {
  if (invocationId)
    sendAISignal(
      { invocationId, signal, ...(recordId ? { recordId } : {}) },
      `ai-${signal}:${invocationId}${recordId ? ":" + recordId : ""}`,
    );
}

export function sendAISignal(input: Feedback, key?: string) {
  // Signals are best effort; losing an observation cannot fail a form save.
  void recordAIFeedback(input, key).catch(() => undefined);
}

export function useAIFormAdoption() {
  const applied = useRef(
    new Map<string, Map<string, AISuggestionApplication>>(),
  );
  const latest = useRef(new Map<string, string>());

  function add(invocationId: string, applications: AISuggestionApplication[]) {
    const fields = applied.current.get(invocationId) ?? new Map();
    for (const entry of applications) {
      const { field } = entry.suggestion;
      fields.set(field, entry);
      latest.current.set(field, invocationId);
    }
    applied.current.set(invocationId, fields);
  }

  function recordAppliedValue(field: string, value: unknown) {
    const source = latest.current.get(field);
    const entry = source ? applied.current.get(source)?.get(field) : undefined;
    if (entry) entry.applied = value;
  }

  function saved(
    submissionId: string | undefined,
    values: Record<string, unknown>,
  ) {
    if (!submissionId) return;
    for (const [invocationId, fields] of applied.current) {
      const outcomes = [...fields].map(([field, entry]) => {
        const value = values[field];
        const outcome =
          latest.current.get(field) !== invocationId || value === undefined
            ? "removed"
            : Object.is(value, entry.applied)
              ? "unchanged"
              : Object.is(value, entry.previous)
                ? "removed"
                : "edited";
        return { field, outcome } as const;
      });
      sendAISignal(
        { invocationId, signal: "submitted", submissionId, fields: outcomes },
        `ai-save:${invocationId}:${submissionId}`,
      );
    }
    applied.current.clear();
    latest.current.clear();
  }

  return { add, recordAppliedValue, saved };
}
