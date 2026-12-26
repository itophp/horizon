import { Send, UserRound } from "lucide-react";
import { useTranslation } from "react-i18next";
import { EntityAvatar } from "@/components/shared/controls";
import { Badge } from "@/components/ui/badge";
import { ShortDate } from "@/features/identity/shared";
import type { Instance } from "./instances";
import { StepTitle } from "./step-display";

export function approvalSteps({ planned = [], nodes }: Instance) {
  return Array.from(
    { length: Math.max(planned.length, nodes.length) },
    (_, i) => {
      const step = planned[i];
      const node = nodes[i];
      const remaining =
        step?.accountIds.map((id, j) => ({
          id,
          name: step.names?.[j],
        })) ?? [];
      // The same approver can occur more than once. Each record consumes one
      // occurrence in its step, never a different member or an unmapped ID.
      const records =
        node?.participants.map((record) => {
          const index = remaining.findIndex(
            ({ id }) => id > 0 && id === record.accountId,
          );
          const person = index < 0 ? undefined : remaining.splice(index, 1)[0];
          return { record, person };
        }) ?? [];
      const matched =
        !!step &&
        !!node &&
        !remaining.length &&
        records.every(({ person }) => person);
      return { step, node, records, remaining, matched };
    },
  );
}

export function InstancePerson({ name }: { name: string }) {
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-2.5">
      <EntityAvatar name={name} seed={name.codePointAt(0)} />
      <span className="min-w-0 wrap-anywhere">{name}</span>
    </span>
  );
}

const stepClass =
  "relative ms-2.5 space-y-3 border-s ps-6 pb-6 last:border-transparent last:pb-0";
const markerClass =
  "absolute -start-2.5 top-0 grid size-5 place-items-center rounded-full bg-muted text-muted-foreground ring-4 ring-card";

export function InstanceFlow({
  item,
  steps,
  name,
}: {
  item: Instance;
  steps: ReturnType<typeof approvalSteps>;
  name: (id: number) => string;
}) {
  const { t } = useTranslation("approval");
  const unmatched =
    !!item.planned?.length &&
    !!item.nodes.length &&
    steps.some(({ matched }) => !matched);
  return (
    <section
      aria-label={t("route.title")}
      className="space-y-4 border-t pt-5 text-sm wrap-anywhere"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold">{t("route.title")}</h3>
        {item.branchName && (
          <span className="text-muted-foreground">{item.branchName}</span>
        )}
      </div>
      {!item.nodes.length && (
        <p className="text-muted-foreground">{t("noProgress")}</p>
      )}
      {unmatched && (
        <p className="text-muted-foreground">{t("rule.unmatched")}</p>
      )}
      <ol>
        {steps.map(({ step, node, records, remaining }, i) => (
          <li
            key={node?.id ?? i}
            className={stepClass + " scroll-mt-24"}
            id={node ? "approval-step-" + i : undefined}
            tabIndex={node ? -1 : undefined}
          >
            <span aria-hidden="true" className={markerClass}>
              <UserRound className="size-3" />
            </span>
            <h4 className="flex flex-wrap items-center gap-2 font-medium">
              <StepTitle step={step} index={i} />
              <span className="text-xs font-normal text-muted-foreground">
                {t(`modes.${step?.mode ?? node.mode}`)}
              </span>
              {node && step && step.mode !== node.mode && (
                <span className="text-xs font-normal text-muted-foreground">
                  {t("recordedMode", { mode: t(`modes.${node.mode}`) })}
                </span>
              )}
            </h4>
            {remaining.map((person, j) => (
              <div className="flex flex-wrap items-center gap-2" key={j}>
                <InstancePerson name={person.name || name(person.id)} />
                {unmatched && (
                  <span className="text-xs text-muted-foreground">
                    {t("rule.planned")}
                  </span>
                )}
              </div>
            ))}
            {records.map(({ record, person }, j) => (
              <article key={j} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                  <InstancePerson
                    name={person?.name || name(record.accountId)}
                  />
                  {unmatched && !person && (
                    <span className="text-xs text-muted-foreground">
                      {t("timeline")}
                    </span>
                  )}
                  <Badge
                    variant={
                      record.status === "rejected" ? "destructive" : "secondary"
                    }
                  >
                    {t(`business.${record.status}`)}
                  </Badge>
                  {record.time && (
                    <span className="text-xs text-muted-foreground">
                      <ShortDate value={record.time} />
                    </span>
                  )}
                </div>
                {record.opinion && (
                  <p className="ps-10 whitespace-pre-wrap">{record.opinion}</p>
                )}
              </article>
            ))}
          </li>
        ))}
        {!!item.ccAccountIds.length && (
          <li className={stepClass}>
            <span aria-hidden="true" className={markerClass}>
              <Send className="size-3" />
            </span>
            <h4 className="font-medium">{t("route.copies")}</h4>
            {item.ccAccountIds.map((id, i) => (
              <div className="flex" key={i}>
                <InstancePerson name={name(id)} />
              </div>
            ))}
          </li>
        )}
      </ol>
    </section>
  );
}
