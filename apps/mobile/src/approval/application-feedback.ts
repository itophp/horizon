import { useEffect, useEffectEvent, useLayoutEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { ApiError } from "@/api/client/request";
import { errorText } from "@/lib/error-text";
import type { Field } from "@/features/approval/design";
import type { Evaluation } from "@/features/approval/step-display";
import { useMobileToast } from "../ui/toast";
import { locateField } from "./application-model";

export function useApplicationFeedback(fields: Field[], error: unknown) {
  const { t, i18n } = useTranslation("approval");
  const { toast, notify, dismiss } = useMobileToast();
  const container = useRef<HTMLFieldSetElement>(null);
  const target = useRef<Element | null>(null);

  // A pending evaluation disables native controls. Focus only after React
  // has committed the unlocked fieldset, without opening a picker.
  useLayoutEffect(() => {
    const element = target.current;
    target.current = null;
    if (!element?.isConnected) return;
    element.scrollIntoView?.({ block: "center", inline: "nearest" });
    element
      .querySelector<HTMLElement>(
        'input:not([type="hidden"],[readonly]),textarea,button:not(:disabled),[role="combobox"]',
      )
      ?.focus({ preventScroll: true });
  });

  function show(message: string, element?: Element | null) {
    target.current = element ?? null;
    notify(message);
  }
  function departmentRequired() {
    show(
      t("mobile:missingDepartment"),
      container.current?.querySelector(".mobile-department"),
    );
  }
  function fieldTarget(path: string) {
    const hit = locateField(fields, path);
    if (!hit) return;
    const group = container.current?.querySelector(
      ".mobile-answer-fields > .grid",
    )?.children[hit.index];
    if (hit.row === undefined) return { label: hit.label, element: group };
    const cell =
      group?.children[hit.row + 1]?.querySelector(":scope > .grid")?.children[
        hit.column
      ];
    return {
      label: t("item", { index: hit.row + 1 }) + " · " + hit.label,
      element: cell ?? group,
    };
  }
  function required(path: string) {
    const field = fieldTarget(path);
    show(t("mobile:missingField", { field: field?.label }), field?.element);
  }
  function report(problem: unknown) {
    if (problem === true || problem instanceof z.ZodError)
      return show(t("invalid"));
    if (problem instanceof ApiError && problem.issue?.field) {
      const field = fieldTarget(problem.issue.field);
      if (field) {
        const labeled = new ApiError(
          problem.code,
          problem.status,
          { ...problem.issue, field: field.label },
          problem.reference,
        );
        return show(errorText(labeled, t), field.element);
      }
    }
    show(errorText(problem, t));
  }

  const reportActionError = useEffectEvent(report);
  useEffect(() => {
    if (error) reportActionError(error);
  }, [error]);

  function checkRoute(
    evaluation: Evaluation,
    missing: Evaluation["nodes"][number] | undefined,
    allSkipped: boolean,
  ) {
    const { route } = evaluation;
    const flow = container.current?.querySelector("section[aria-busy]");
    const step = (index: number) =>
      flow?.querySelector("ol")?.children[index + 1] ?? flow;
    if (missing) {
      const index =
        route?.routeNodes.findIndex((n) => n.nodeId === missing.nodeId) ?? -1;
      show(
        t("mobile:missingApprover", { step: missing.step }),
        index < 0 ? flow : step(index),
      );
      return false;
    }
    if (allSkipped) {
      show(
        t("route.needsApprover"),
        flow?.querySelector("li:has(fieldset)") ?? flow,
      );
      return false;
    }
    if (!route) return true;
    const issue = (reason: string, constraint?: string) => {
      const key = "admin:errors.issue." + reason;
      return i18n.exists(key) ? t(key, { constraint }) : t("invalid");
    };
    const index = route.routeNodes.findIndex((node) => node.issue);
    const node = route.routeNodes[index];
    if (route.routeIssue)
      show(issue(route.routeIssue, route.routeIssueDetail), flow);
    else if (node?.issue)
      show(issue(node.issue, node.issueDetail), step(index));
    else if (route.ccIssue)
      show(
        route.ccIssue === "inactiveParticipant"
          ? t("route.inactiveCopy")
          : issue(route.ccIssue),
        flow?.nextElementSibling,
      );
    else return true;
    return false;
  }
  return {
    container,
    toast,
    notify,
    dismiss,
    required,
    departmentRequired,
    report,
    checkRoute,
  };
}
