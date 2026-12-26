import { lazy, Suspense, useMemo, useState } from "react";
import { Plus, Trash2, GitBranch, Mail } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { type Diagram, type DiagramNode } from "@/features/orchestration/graph";
import { connectionId } from "@/features/orchestration/connections";
import "@/features/orchestration/orchestration.css";
import {
  managers,
  modes,
  groupModes,
  choiceModes,
  extendedSelectors,
  newNode,
  replaceAt,
  type Branch,
  type Node,
  type Field,
} from "./design";
import { Conditions } from "./conditions";
import { RowActions } from "./fields";
import { Reference, useNodeLabels } from "./references";

const WorkflowGraph = lazy(async () => ({
  default: (await import("@/features/orchestration/graph")).WorkflowGraph,
}));
type Props = {
  rows: Branch[];
  fields: Field[];
  organizationId: number;
  disabled: boolean;
  onChange: (next: Branch[]) => void;
};

export function Paths({
  rows,
  fields,
  organizationId,
  disabled,
  onChange,
}: Props) {
  const { t } = useTranslation("approval");
  const [current, setCurrent] = useState("");
  const row = rows.find((b) => b.id === current) ?? rows[0];
  function addBranch() {
    const id = crypto.randomUUID();
    onChange([
      ...rows,
      { id, when: { organizationId, departmentId: 0 }, nodes: [], cc: [] },
    ]);
    setCurrent(id);
  }
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        {rows.map((item, i) => (
          <Button
            key={item.id}
            type="button"
            size="sm"
            variant={item === row ? "secondary" : "ghost"}
            aria-pressed={item === row}
            onClick={() => setCurrent(item.id)}
          >
            <GitBranch />
            {item.name?.trim() || t("path", { index: i + 1 })}
          </Button>
        ))}
        <Button type="button" size="sm" variant="outline" onClick={addBranch}>
          <Plus />
          {t("addPath")}
        </Button>
        {row && (
          <Button
            className="ms-auto"
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t("removePath")}
            onClick={() => onChange(rows.filter((b) => b !== row))}
          >
            <Trash2 />
          </Button>
        )}
      </div>
      {row ? (
        <BranchEditor
          key={row.id}
          row={row}
          fields={fields}
          disabled={disabled}
          change={(patch) =>
            onChange(replaceAt(rows, rows.indexOf(row), { ...row, ...patch }))
          }
        />
      ) : (
        <div className="rounded-xl border border-dashed bg-muted/20 p-7 text-center text-sm text-muted-foreground">
          {t("emptyPath")}
        </div>
      )}
    </div>
  );
}

function BranchEditor({
  row,
  fields,
  disabled,
  change,
}: {
  row: Branch;
  fields: Field[];
  disabled: boolean;
  change: (patch: Partial<Branch>) => void;
}) {
  const { t } = useTranslation("approval");
  const [focus, setFocus] = useState("start");
  const people = useNodeLabels(
    "accounts",
    row.nodes.flatMap((n) =>
      n.selector === "account"
        ? [n.accountId]
        : n.selector === "multi_account"
          ? (n.members?.map((m) => m.accountId) ?? [])
          : [],
    ),
    disabled,
    "design",
  );
  const roles = useNodeLabels(
    "roles",
    row.nodes.flatMap((n) => (n.selector === "iam_role" ? [n.roleId] : [])),
    disabled,
  );
  const department = useNodeLabels(
    "departments",
    [row.when.departmentId],
    disabled,
  );
  const diagram = useMemo<Diagram>(() => {
    function card(
      id: string,
      kind: DiagramNode["kind"],
      title: string,
      subtitle: string,
      badge = "",
    ): DiagramNode {
      return { id, kind, compiled: true, display: { title, subtitle, badge } };
    }
    function summary(n: Node) {
      const type = t(`selectors.${n.selector}`);
      if (n.selector === "supervisor_chain" && n.levels)
        return t("supervisorSummary", { count: n.levels });
      if (n.selector === "account")
        return people?.find((p) => p.id === n.accountId)?.label || type;
      if (n.selector === "iam_role")
        return roles?.find((r) => r.id === n.roleId)?.label || type;
      if (n.selector === "multi_account")
        return (
          n.members
            ?.map((m) => people?.find((p) => p.id === m.accountId)?.label)
            .filter(Boolean)
            .join(", ") || type
        );
      return type;
    }
    const nodes = [
      card(
        "start",
        "start",
        t("applicant"),
        row.when.departmentId
          ? department?.[0]?.label || t("department")
          : row.condition
            ? ""
            : t("everyone"),
      ),
      ...row.nodes.map((n, i) =>
        card(
          "step" + i,
          "step",
          n.name?.trim() || t("step", { index: i + 1 }),
          summary(n),
          n.condition
            ? t("rule.conditionalBadge", { mode: t(`modes.${n.mode}`) })
            : t(`modes.${n.mode}`),
        ),
      ),
      card("end", "end", t("end"), ""),
    ];
    return {
      name: t("paths"),
      version: "1.0",
      hash: row.id,
      nodes,
      edges: nodes
        .slice(1)
        .map((n, i) => ({ from: nodes[i].id, to: n.id, kind: "control" })),
    };
  }, [
    row.id,
    row.nodes,
    row.when.departmentId,
    row.condition,
    people,
    roles,
    department,
    t,
  ]);
  const index = row.nodes.findIndex((_, i) => focus === "step" + i);
  const selected = index >= 0 ? focus : "start";
  function insert(i: number) {
    const nodes = [...row.nodes];
    nodes.splice(i, 0, {
      ...newNode("direct_supervisor"),
      nodeId: crypto.randomUUID(),
    });
    change({ nodes });
    setFocus("step" + i);
  }
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="w-44"
          aria-label={t("rule.pathName")}
          placeholder={t("rule.pathName")}
          value={row.name ?? ""}
          onChange={(e) => change({ name: e.target.value })}
        />
        {row.when.departmentId > 0 && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={disabled}
            onClick={() => change({ when: { ...row.when, departmentId: 0 } })}
          >
            {t("clearDepartmentLimit", {
              department: department?.[0]?.label || t("department"),
            })}
          </Button>
        )}
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => insert(row.nodes.length)}
        >
          <Plus />
          {t("addApprover")}
        </Button>
      </div>
      <Conditions
        label={t("rule.pathWhen")}
        rule={row.condition}
        fields={fields}
        disabled={disabled}
        onChange={(condition) => change({ condition })}
      />
      <div className="grid overflow-hidden rounded-xl border lg:grid-cols-[minmax(0,1fr)_340px]">
        <div className="min-w-0 bg-muted/20 [&_.orchestration-canvas]:m-0 [&_.orchestration-canvas]:h-[500px] [&_.orchestration-canvas]:rounded-none [&_.orchestration-canvas]:border-0 [&_.orchestration-graph]:top-12">
          <Suspense
            fallback={
              <p role="status" className="p-4 text-sm">
                {t("busy")}
              </p>
            }
          >
            <WorkflowGraph
              diagram={diagram}
              selected={selected}
              insertOnly
              onSelect={(id) => setFocus(id === "end" ? "start" : id)}
              onAdd={
                disabled
                  ? undefined
                  : (request) => {
                      if (request.kind !== "insert") return;
                      const i = diagram.edges.findIndex(
                        (e) => connectionId(e) === request.edgeId,
                      );
                      if (i === -1) return;
                      insert(i);
                    }
              }
            />
          </Suspense>
        </div>
        <aside className="min-w-0 space-y-4 border-t bg-background p-4 lg:border-s lg:border-t-0">
          <h4 className="border-b pb-3 text-sm font-semibold">
            {t("settings")}
          </h4>
          <ChoiceSelect
            aria-label={t("selectNode")}
            value={selected}
            options={diagram.nodes
              .slice(0, -1)
              .map((n) => ({ value: n.id, label: n.display!.title }))}
            onChange={setFocus}
          />
          {selected === "start" && (
            <p className="text-sm leading-6 text-muted-foreground">
              {t("startHint")}
            </p>
          )}
          {index >= 0 && (
            <>
              <Label className="grid gap-2">
                {t("rule.nodeName")}
                <Input
                  value={row.nodes[index].name ?? ""}
                  placeholder={t("step", { index: index + 1 })}
                  onChange={(e) =>
                    change({
                      nodes: replaceAt(row.nodes, index, {
                        ...row.nodes[index],
                        nodeId: row.nodes[index].nodeId ?? crypto.randomUUID(),
                        name: e.target.value,
                      }),
                    })
                  }
                />
              </Label>
              <Conditions
                label={t("rule.nodeWhen")}
                rule={row.nodes[index].condition}
                fields={fields}
                disabled={disabled}
                onChange={(condition) =>
                  change({
                    nodes: replaceAt(row.nodes, index, {
                      ...row.nodes[index],
                      nodeId: row.nodes[index].nodeId ?? crypto.randomUUID(),
                      condition,
                    }),
                  })
                }
              />
              <Approver
                node={row.nodes[index]}
                disabled={disabled}
                update={(node) =>
                  change({ nodes: replaceAt(row.nodes, index, node) })
                }
              />
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={disabled}
                onClick={() => {
                  const nodes = [...row.nodes];
                  nodes.splice(index + 1, 0, {
                    ...row.nodes[index],
                    nodeId: crypto.randomUUID(),
                  });
                  change({ nodes });
                  setFocus("step" + (index + 1));
                }}
              >
                {t("rule.copyStep")}
              </Button>
              <RowActions
                rows={row.nodes}
                index={index}
                onChange={(nodes) => {
                  change({ nodes });
                  const i = nodes.indexOf(row.nodes[index]);
                  setFocus(i < 0 ? "start" : "step" + i);
                }}
              />
            </>
          )}
        </aside>
      </div>
      <section
        aria-label={t("branchCC")}
        className="space-y-3 rounded-xl border bg-muted/15 p-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="space-y-1">
            <h4 className="flex items-center gap-2 text-sm font-semibold">
              <Mail className="size-4 text-muted-foreground" />
              {t("branchCC")}
              {!!row.cc.length && (
                <span className="rounded-md bg-muted px-1.5 text-xs tabular-nums text-muted-foreground">
                  {row.cc.length}
                </span>
              )}
            </h4>
            <p className="text-xs text-muted-foreground">{t("ccHint")}</p>
          </div>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() =>
              change({ cc: [...row.cc, { selector: "account", accountId: 0 }] })
            }
          >
            <Plus />
            {t("addCC")}
          </Button>
        </div>
        {!!row.cc.length && (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {row.cc.map((member, i) => (
              <div key={i} className="flex min-w-0 items-start gap-1">
                <Reference
                  source="accounts"
                  label={t("cc")}
                  showClear={false}
                  disabled={disabled}
                  id={member.accountId}
                  onChange={(accountId) =>
                    change({
                      cc: replaceAt(row.cc, i, {
                        selector: "account",
                        accountId,
                      }),
                    })
                  }
                />
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t("removeCC")}
                  disabled={disabled}
                  onClick={() =>
                    change({ cc: row.cc.filter((_, index) => index !== i) })
                  }
                >
                  <Trash2 />
                </Button>
              </div>
            ))}
          </div>
        )}
      </section>
    </>
  );
}

function Members({
  members,
  disabled,
  label,
  onChange,
}: {
  members: Branch["cc"];
  disabled: boolean;
  label: string;
  onChange: (items: Branch["cc"]) => void;
}) {
  return (
    <div className="space-y-2">
      {members.map((member, i) => (
        <div key={i} className="flex flex-wrap items-center gap-1">
          <Reference
            source="accounts"
            label={label}
            disabled={disabled}
            id={member.accountId}
            onChange={(accountId) =>
              onChange(
                replaceAt(members, i, { selector: "account", accountId }),
              )
            }
          />
          <RowActions rows={members} index={i} onChange={onChange} />
        </div>
      ))}
    </div>
  );
}

function Approver({
  node,
  update,
  disabled,
}: {
  node: Node;
  update: (node: Node) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation("approval");
  const selectors = [
    ...managers,
    "account",
    "applicant_choice",
    "iam_role",
    ...extendedSelectors,
  ];
  return (
    <div className="space-y-3">
      <div className="space-y-2">
        <p className="text-xs font-medium text-muted-foreground">
          {t("approver")}
        </p>
        <ChoiceSelect
          aria-label={t("approver")}
          value={node.selector}
          options={selectors.map((value) => ({
            value,
            label: t(`selectors.${value}`),
          }))}
          onChange={(v) =>
            update({
              ...newNode(v as Node["selector"]),
              name: node.name,
              nodeId: node.nodeId ?? crypto.randomUUID(),
              condition: node.condition,
            })
          }
        />
      </div>
      {node.selector === "account" && (
        <Reference
          source="accounts"
          label={t("account")}
          id={node.accountId}
          disabled={disabled}
          onChange={(accountId) => update({ ...node, accountId })}
        />
      )}
      {node.selector === "iam_role" && (
        <Reference
          source="roles"
          label={t("role")}
          id={node.roleId}
          disabled={disabled}
          onChange={(roleId) => update({ ...node, roleId })}
        />
      )}
      {node.selector === "multi_account" && (
        <>
          <Members
            members={node.members ?? []}
            disabled={disabled}
            label={t("account")}
            onChange={(members) => update({ ...node, members })}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() =>
              update({
                ...node,
                members: [
                  ...(node.members ?? []),
                  { selector: "account", accountId: 0 },
                ],
              })
            }
          >
            <Plus />
            {t("addMember")}
          </Button>
        </>
      )}
      {(node.selector === "supervisor_chain" ||
        node.selector === "manager_chain") && (
        <Label>
          {t("levels")}
          <Input
            type="number"
            min={1}
            step={1}
            value={node.levels ?? ""}
            onChange={(e) =>
              update({
                ...node,
                levels: e.target.value ? Number(e.target.value) : undefined,
              })
            }
          />
        </Label>
      )}
      {(node.selector === "iam_role" ||
        node.selector === "multi_account" ||
        node.selector === "applicant_choice") && (
        <div className="space-y-2">
          <p className="text-xs font-medium text-muted-foreground">
            {t("mode")}
          </p>
          <ChoiceSelect
            aria-label={t("mode")}
            value={node.mode}
            options={(node.selector === "iam_role"
              ? modes
              : node.selector === "applicant_choice"
                ? choiceModes
                : groupModes
            ).map((value) => ({ value, label: t(`modes.${value}`) }))}
            onChange={(mode) => update({ ...node, mode } as Node)}
          />
        </div>
      )}
      {node.selector === "applicant_choice" && (
        <p className="text-xs text-muted-foreground">{t("choiceHint")}</p>
      )}
      {node.selector === "supervisor_chain" && (
        <p className="text-xs text-muted-foreground">{t("supervisorHint")}</p>
      )}
      {node.selector === "manager_chain" && (
        <p className="text-xs text-muted-foreground">{t("designOnly")}</p>
      )}
    </div>
  );
}
