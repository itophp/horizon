import { useId } from "react";
import { useTranslation } from "react-i18next";
import type { AiConfigAgentPublishInput } from "@/api/generated/capability-ai-config";

type Members = NonNullable<AiConfigAgentPublishInput["subAgents"]>;
type Point = { x: number; y: number };
const width = 162;
const height = 54;

// Place each worker after its last prerequisite. This is a view of the
// assignment DAG, not a queue of batches or an executable Workflow definition.
function layout(members: Members) {
  const remaining = new Set(members);
  const placed = new Set<string>();
  const rows: string[][] = [];
  while (remaining.size) {
    const ready = [...remaining].filter(
      (member) => member.dependsOn?.every((ref) => placed.has(ref)) ?? true,
    );
    if (!ready.length) return;
    rows.push(ready.map(({ ref }) => ref));
    for (const member of ready) {
      placed.add(member.ref);
      remaining.delete(member);
    }
  }
  const columns = Math.max(...rows.map((row) => row.length));
  const graphWidth = columns * (width + 16);
  const graphHeight = (rows.length + 2) * (height + 32);
  const positions = new Map<string, Point>();
  [["start"], ...rows, ["end"]].forEach((row, i) =>
    row.forEach((ref, j) =>
      positions.set(ref, {
        x: (graphWidth / row.length) * (j + 0.5),
        y: (height + 32) * (i + 0.5),
      }),
    ),
  );
  const edges: [string, string][] = [];
  const outgoing = new Set(members.flatMap((member) => member.dependsOn ?? []));
  for (const member of members) {
    for (const dep of member.dependsOn?.length ? member.dependsOn : ["start"])
      edges.push([dep, member.ref]);
    if (!outgoing.has(member.ref)) edges.push([member.ref, "end"]);
  }
  return { positions, edges, graphWidth, graphHeight };
}

export function AgentTeamGraph({
  members,
  label,
}: {
  members: Members;
  label: (ref: string) => string;
}) {
  const { t } = useTranslation("governance", {
    keyPrefix: "aiSettings.agents.team",
  });
  const marker = useId();
  const graph = layout(members);
  if (!graph) return <p role="alert">{t("invalidGraph")}</p>;
  const { positions, edges, graphWidth, graphHeight } = graph;
  const title = (ref: string) =>
    ref === "start" ? t("input") : ref === "end" ? t("summary") : label(ref);
  return (
    <figure className="grid min-w-0 gap-2">
      <figcaption className="text-sm font-medium">{t("graph")}</figcaption>
      <div
        className="max-h-96 min-w-0 overflow-auto rounded-lg border bg-muted/30"
        tabIndex={0}
        role="region"
        aria-label={t("graph")}
      >
        <div
          aria-hidden
          className="relative mx-auto"
          style={{ width: graphWidth, height: graphHeight }}
        >
          <svg
            width={graphWidth}
            height={graphHeight}
            className="absolute inset-0 text-muted-foreground"
          >
            <defs>
              <marker
                id={marker}
                markerWidth="6"
                markerHeight="6"
                refX="5"
                refY="3"
                orient="auto"
              >
                <path d="M0 0 6 3 0 6Z" fill="currentColor" />
              </marker>
            </defs>
            {edges.map(([source, target]) => {
              const from = positions.get(source)!;
              const to = positions.get(target)!;
              const mid = (from.y + to.y) / 2;
              return (
                <path
                  key={source + ":" + target}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.4"
                  markerEnd={`url(#${marker})`}
                  d={`M${from.x} ${from.y + height / 2} C${from.x} ${mid} ${to.x} ${mid} ${to.x} ${to.y - height / 2 - 2}`}
                />
              );
            })}
          </svg>
          {[...positions].map(([ref, { x, y }]) => (
            <div
              key={ref}
              title={title(ref)}
              className={
                "absolute grid place-items-center rounded-lg border px-2 text-center text-xs font-medium shadow-xs " +
                (ref === "start" || ref === "end"
                  ? "bg-primary text-primary-foreground"
                  : "bg-card text-card-foreground")
              }
              style={{
                width,
                height,
                left: x - width / 2,
                top: y - height / 2,
              }}
            >
              <span className="line-clamp-2 break-words">{title(ref)}</span>
            </div>
          ))}
        </div>
        <ul className="sr-only">
          {edges.map(([from, to]) => (
            <li key={from + ":" + to}>
              {t("edge", { from: title(from), to: title(to) })}
            </li>
          ))}
        </ul>
      </div>
    </figure>
  );
}
