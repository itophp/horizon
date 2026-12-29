import type { TFunction } from "i18next";
import { i18n } from "@/i18n";
import type { BusinessObject, RequirementDocument, Step } from "./model";
import { projectGraph, type GraphMode } from "./graph-model";
import {
  referrers,
  releaseScope,
  linkedKinds,
  describe,
  describeLinks,
} from "./review-data";

function text(value: string) {
  return value
    .replace(
      /[&<>|\\\x60*_~[\]#!]/gu,
      (char) => "&#" + char.charCodeAt(0) + ";",
    )
    .replace(/\r\n?|\n/g, "<br>");
}
// Keep the original Markdown syntax in a blockquote, including nested tables
// and code blocks. A pasted, unclosed fence cannot swallow the next section.
function markdownBody(value: string) {
  return value
    .split(/\r\n?|\n/)
    .map((line) => "> " + line)
    .join("\n");
}
function mermaidLabel(value: string) {
  return value
    .replace(/\s+/gu, " ")
    .replace(/[^\p{L}\p{N} .,_-]/gu, (char) => "#" + char.codePointAt(0) + ";");
}
function diagram(doc: RequirementDocument, steps: Step[], mode: GraphMode) {
  const graph = projectGraph(
    { doc, steps, selectedId: "", highlightIds: [] },
    mode,
  );
  if (!graph.nodes.length) return "";
  const lines = ["~~~mermaid", "flowchart TD"];
  // Use the business identity rather than the row position. Arbitrary input
  // cannot introduce Mermaid syntax or break references between diagrams.
  const names = new Map(
    graph.nodes.map((node) => [
      node.key,
      "n" +
        Array.from(node.id, (c) => c.codePointAt(0)?.toString(16)).join("_"),
    ]),
  );
  for (const node of graph.nodes) {
    const name = mermaidLabel(
      [node.id, node.name, node.detail].filter(Boolean).join(" · "),
    );
    lines.push(
      "  " +
        names.get(node.key) +
        (node.dependency ? '(["' + name + '"])' : '["' + name + '"]'),
    );
  }
  for (const edge of graph.edges) {
    const condition = edge.branches
      .map((b) => b.edge.condition)
      .filter(Boolean)
      .join(", ");
    const label = condition ? '|"' + mermaidLabel(condition) + '"|' : "";
    lines.push(
      "  " +
        names.get(edge.source) +
        (edge.crossFlow ? " -.->" : " -->") +
        label +
        " " +
        names.get(edge.target),
    );
  }
  return lines.concat("~~~").join("\n");
}

const versioned = (row: BusinessObject) => row.id + "@" + row.version;
const ids = (rows: BusinessObject[]) => rows.map(versioned).join(", ");
const unique = (values: string[]) => [...new Set(values)].join(", ");
const base = (row: BusinessObject) => [row.id, row.name, row.version];

export function renderMarkdown(
  doc: RequirementDocument,
  plan: string,
  version: string,
  t: TFunction,
) {
  const label = (key: string) => t("projects:review." + key);
  const heading = (row: BusinessObject) =>
    "### " + text(versioned(row) + " " + row.name);
  const table = (keys: string[], rows: string[][]) => {
    if (!rows.length) return label("empty");
    const row = (cells: string[]) =>
      "| " +
      cells.map((value) => text(value || label("none"))).join(" | ") +
      " |";
    return [
      row(keys.map(label)),
      row(keys.map(() => "---")),
      ...rows.map(row),
    ].join("\n");
  };
  const incoming = referrers(doc);
  const scope = releaseScope(doc);
  const prefix = ["id", "name", "version"];
  const sections = [
    "# " + label("title") + " · " + text(plan),
    [
      label("plan"),
      text(plan),
      label("version"),
      text(version),
      label("scope"),
    ].join(" · "),
    "## " + label("release"),
    t("projects:review.releaseSummary", {
      count: scope.filter((row) => row.included).length,
    }),
    label("releaseHint"),
    table(
      [...prefix, "status", "apps", ...linkedKinds],
      scope.map((group) => [
        ...base(group.feature),
        group.feature.status ? label(group.feature.status) : "",
        ids(group.apps),
        ...linkedKinds.map((k) => ids(group[k])),
      ]),
    ),
    "## " + label("apps"),
    table(
      [...prefix, "group"],
      doc.apps.map((app) => [...base(app), app.group]),
    ),
    "## " + label("flows"),
    table(
      [...prefix, "featureIds", "steps", "storyFlow"],
      doc.flows.map((flow) => {
        const steps = doc.steps.filter((step) => step.flowId === flow.id);
        return [
          ...base(flow),
          flow.featureIds.join(", "),
          ids(steps),
          unique(steps.flatMap((step) => step.storyIds)),
        ];
      }),
    ),
    "## " + label("steps"),
    table(
      [
        ...prefix,
        "flowId",
        "role",
        "appId",
        "storyIds",
        "pageIds",
        "fieldIds",
        "edges",
      ],
      doc.steps.map((step) => [
        ...base(step),
        step.flowId,
        step.role,
        step.appId,
        step.storyIds.join(", "),
        step.pageIds.join(", "),
        step.fieldIds.join(", "),
        describeLinks(step.edges),
      ]),
    ),
  ];
  for (const [key, mode] of [
    ["system", "steps"],
    ["flowGraph", "flows"],
    ["applicationGraph", "apps"],
  ] as const) {
    const graph = diagram(doc, doc.steps, mode);
    if (graph) sections.push("## " + label(key), graph);
  }
  if (doc.steps.length) sections.push("## " + label("flowDiagrams"));
  for (const flow of doc.flows) {
    const graph = diagram(
      doc,
      doc.steps.filter((step) => step.flowId === flow.id),
      "steps",
    );
    if (graph) sections.push(heading(flow), graph);
  }
  sections.push("## " + label("stories"));
  if (!doc.stories.length) sections.push(label("empty"));
  for (const story of doc.stories) {
    const steps = doc.steps.filter((step) => step.storyIds.includes(story.id));
    sections.push(
      heading(story),
      table(
        ["flows", "steps", "source"],
        [[unique(steps.map((step) => step.flowId)), ids(steps), story.source]],
      ),
      "#### " + label("description"),
      markdownBody(story.description || label("none")),
      "#### " + label("acceptance"),
      markdownBody(story.acceptance || label("none")),
    );
  }
  sections.push(
    "## " + label("pages"),
    table(
      [
        ...prefix,
        "appId",
        "parentId",
        "kind",
        "role",
        "fieldIds",
        "jumps",
        "rule",
        "source",
        "referrers",
      ],
      doc.pages.map((page) => [
        ...base(page),
        page.appId,
        page.parentId,
        page.kind,
        page.role,
        page.fieldIds.join(", "),
        describeLinks(page.jumps),
        page.rule,
        page.source,
        describe(t, "referrers", incoming("pages", page.id)),
      ]),
    ),
    "## " + label("objects"),
    table(prefix, doc.objects.map(base)),
    "## " + label("fields"),
    table(
      [
        ...prefix,
        "objectId",
        "kind",
        "refObjectId",
        "rule",
        "source",
        "referrers",
      ],
      doc.fields.map((field) => [
        ...base(field),
        field.objectId,
        field.kind,
        field.refObjectId,
        field.rule,
        field.source,
        describe(t, "referrers", incoming("fields", field.id)),
      ]),
    ),
  );
  return sections.join("\n\n") + "\n";
}

export function exportMarkdown(
  doc: RequirementDocument,
  plan: string,
  version: string,
): void {
  const md = renderMarkdown(doc, plan, version, i18n.t);
  const anchor = document.createElement("a");
  const url = URL.createObjectURL(
    new Blob([md], { type: "text/markdown;charset=utf-8" }),
  );
  try {
    anchor.href = url;
    anchor.download =
      [i18n.t("projects:review.title"), plan, version]
        .join("-")
        .replace(/[<>:"/\\|?*\p{Cc}]/gu, "_") + ".md";
    anchor.click();
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 5000);
  }
}
