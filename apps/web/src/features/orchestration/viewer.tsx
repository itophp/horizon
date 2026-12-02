import { Alert } from "@/components/ui/alert";
import { EmptyDescription } from "@/components/ui/empty";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { Button } from "@/components/ui/button";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { WorkflowGraph, type Diagram } from "./graph";
import { connectionCondition, connectionId } from "./connections";
import {
  applyAddition,
  applyRemoval,
  DraftError,
  type AddRequest,
} from "./draft";
import { NodeEditor } from "./node-editor";

export function WorkflowViewer({ diagram: original }: { diagram: Diagram }) {
  const [history, setHistory] = useState<Diagram[]>([original]);
  const diagram = history[history.length - 1];
  const [request, setRequest] = useState<AddRequest>();
  const [direction, setDirection] = useState<"TB" | "LR">("TB");
  const [removalError, setRemovalError] = useState("");
  const { t } = useTranslation("orchestration");
  const [selection, setSelection] = useState({ kind: "node", id: "start" });
  const selected = selection.kind === "node" ? selection.id : "";
  const selectedEdge = selection.kind === "edge" ? selection.id : "";
  const node = diagram.nodes.find((item) => item.id === selected);
  const edge = diagram.edges.find(
    (item) => connectionId(item) === selectedEdge,
  );
  const when = edge && connectionCondition(diagram, edge);
  const selectNode = (id: string) => setSelection({ kind: "node", id });
  const selectEdge = (id: string) => setSelection({ kind: "edge", id });
  const [tab, setTab] = useState<"graph" | "input">("graph");
  const removeNode = (id: string) => {
    try {
      const next = applyRemoval(diagram, id);
      setHistory((items) => [...items, next]);
      selectNode("start");
      setRemovalError("");
    } catch (error) {
      if (!(error instanceof DraftError)) throw error;
      setRemovalError(`editor.${error.code}`);
    }
  };
  return (
    <div className="workflow-viewer">
      <p className="workflow-draft-notice" role="status">
        {t(history.length > 1 ? "editor.draftHint" : "editor.startHint")}
      </p>
      {removalError && (
        <Alert variant="destructive" className="orchestration-problem">
          {t(removalError)}
        </Alert>
      )}
      {history.length > 1 && (
        <div className="orchestration-actions">
          <Button
            variant="ghost"
            type="button"
            className="ai-button is-ghost"
            onClick={() => {
              setHistory((items) => items.slice(0, -1));
              selectNode("start");
              setRemovalError("");
            }}
          >
            {t("editor.undo")}
          </Button>
          <Button
            variant="ghost"
            type="button"
            className="ai-button is-ghost"
            onClick={() => {
              setHistory([original]);
              selectNode("start");
              setRemovalError("");
            }}
          >
            {t("editor.reset")}
          </Button>
        </div>
      )}
      {request && (
        <NodeEditor
          diagram={diagram}
          request={request}
          onClose={() => setRequest(undefined)}
          onAdd={(step, originalCase) => {
            const next = applyAddition(diagram, request, step, originalCase);
            setHistory((items) => [...items, next]);
            selectNode(step.id);
            setRequest(undefined);
          }}
        />
      )}

      <div
        className="orchestration-actions"
        role="group"
        aria-label={t("viewer.views")}
      >
        <Button
          variant="ghost"
          type="button"
          className="ai-button is-ghost"
          aria-pressed={tab === "graph"}
          onClick={() => setTab("graph")}
        >
          {t("viewer.graph")}
        </Button>
        <Button
          variant="ghost"
          type="button"
          className="ai-button is-ghost"
          aria-pressed={tab === "input"}
          onClick={() => setTab("input")}
        >
          {t("viewer.input")}
        </Button>
      </div>
      {tab === "input" ? (
        <pre className="workflow-schema">
          {JSON.stringify(diagram.input ?? {}, null, 2)}
        </pre>
      ) : (
        <>
          <div className="workflow-workbench">
            <WorkflowGraph
              diagram={diagram}
              selected={selected}
              onSelect={selectNode}
              selectedEdge={selectedEdge}
              onSelectEdge={selectEdge}
              onAdd={setRequest}
              direction={direction}
              onDirectionChange={setDirection}
              onRemove={removeNode}
            />
            <aside
              className="workflow-inspector"
              aria-label={t(
                edge ? "viewer.edgeProperties" : "viewer.properties",
              )}
            >
              <strong>
                {t(edge ? "viewer.edgeProperties" : "viewer.properties")}
              </strong>
              <EmptyDescription className="orchestration-empty">
                {t("viewer.hint")}
              </EmptyDescription>
              <label className="orchestration-field">
                <span>{t("viewer.select")}</span>
                <ChoiceSelect
                  value={selected}
                  onChange={(nextValue) => selectNode(nextValue)}
                  options={[
                    { value: "", label: t("viewer.select"), disabled: true },
                    ...diagram.nodes.map((item) => ({
                      value: String(item.id),
                      label: item.id,
                    })),
                  ]}
                />
              </label>
              <label className="orchestration-field">
                <span>{t("viewer.selectEdge")}</span>
                <ChoiceSelect
                  value={selectedEdge}
                  onChange={(nextValue) => selectEdge(nextValue)}
                  options={[
                    {
                      value: "",
                      label: t("viewer.selectEdge"),
                      disabled: true,
                    },
                    ...diagram.edges.map((item) => ({
                      value: String(connectionId(item)),
                      label: t("viewer.connectionOption", {
                        from: item.from,
                        to: item.to,
                        kind: t(`viewer.edge.${item.kind}`),
                      }),
                    })),
                  ]}
                />
              </label>
              {edge && edge.kind !== "data" && (
                <Button
                  variant="ghost"
                  type="button"
                  className="ai-button is-ghost"
                  onClick={() =>
                    setRequest({ kind: "insert", edgeId: connectionId(edge) })
                  }
                >
                  {t("editor.insert")}
                </Button>
              )}
              {node && node.kind !== "start" && node.kind !== "end" && (
                <div className="orchestration-actions">
                  <Button
                    variant="ghost"
                    type="button"
                    className="ai-button is-ghost"
                    onClick={() => removeNode(node.id)}
                  >
                    {t("editor.remove")}
                  </Button>
                  <Button
                    variant="ghost"
                    type="button"
                    className="ai-button is-ghost"
                    onClick={() =>
                      setRequest({
                        kind: "sibling",
                        nodeId: node.id,
                        side: direction === "TB" ? "left" : "top",
                      })
                    }
                  >
                    {t(direction === "TB" ? "editor.addLeft" : "editor.addTop")}
                  </Button>
                  <Button
                    variant="ghost"
                    type="button"
                    className="ai-button is-ghost"
                    onClick={() =>
                      setRequest({
                        kind: "sibling",
                        nodeId: node.id,
                        side: direction === "TB" ? "right" : "bottom",
                      })
                    }
                  >
                    {t(
                      direction === "TB"
                        ? "editor.addRight"
                        : "editor.addBottom",
                    )}
                  </Button>
                </div>
              )}
              {node?.draftStep && (
                <Collapsible defaultOpen>
                  <CollapsibleTrigger className="cursor-pointer text-left focus-visible:outline-2 focus-visible:outline-ring">
                    {t("editor.configuration")}
                  </CollapsibleTrigger>
                  <CollapsibleContent keepMounted>
                    <pre className="workflow-schema">
                      {JSON.stringify(node.draftStep, null, 2)}
                    </pre>
                  </CollapsibleContent>
                </Collapsible>
              )}
              {edge && (
                <dl>
                  <dt>{t("viewer.edgeType")}</dt>
                  <dd>{t(`viewer.edge.${edge.kind}`)}</dd>
                  <dt>{t("viewer.source")}</dt>
                  <dd>{edge.from}</dd>
                  <dt>{t("viewer.target")}</dt>
                  <dd>{edge.to}</dd>
                  <dt>{t("viewer.condition")}</dt>
                  <dd>
                    {when ? (
                      <dl>
                        <dt>{t("viewer.conditionSource")}</dt>
                        <dd>{when.from}</dd>
                        <dt>{t("viewer.conditionField")}</dt>
                        <dd>{when.field}</dd>
                        <dt>{t("viewer.operator")}</dt>
                        <dd>{t("viewer.equals")}</dd>
                        <dt>{t("viewer.conditionValue")}</dt>
                        <dd>
                          <pre>{JSON.stringify(when.equals, null, 2)}</pre>
                        </dd>
                      </dl>
                    ) : (
                      t(
                        edge.kind === "branch"
                          ? "viewer.conditionUnavailable"
                          : "viewer.noCondition",
                      )
                    )}
                  </dd>
                  {edge.kind === "data" && edge.from === "start" && (
                    <dd>{t("viewer.hiddenInputEdge")}</dd>
                  )}
                </dl>
              )}
              {node && (
                <dl>
                  <dt>{t("columns.id")}</dt>
                  <dd>{node.id}</dd>
                  <dt>{t("columns.type")}</dt>
                  <dd>
                    {node.kind === "start" || node.kind === "end"
                      ? t(`graph.${node.kind}`)
                      : t(`kind.${node.kind}`)}
                  </dd>
                  <dt>{t("viewer.compilation")}</dt>
                  <dd>
                    {t(node.compiled ? "viewer.compiled" : "viewer.declared")}
                  </dd>
                  {node.capability && (
                    <>
                      <dt>{t("columns.target")}</dt>
                      <dd>{node.capability}</dd>
                    </>
                  )}
                  {node.version && (
                    <>
                      <dt>{t("viewer.version")}</dt>
                      <dd>{node.version}</dd>
                    </>
                  )}
                  <dt>{t("columns.depends")}</dt>
                  <dd>{node.dependsOn?.join(", ") || t("value.none")}</dd>
                  {!!node.tools?.length && (
                    <>
                      <dt>{t("viewer.tools")}</dt>
                      <dd>
                        {node.tools.map((tool) => (
                          <code key={tool}>{tool}</code>
                        ))}
                      </dd>
                    </>
                  )}
                  {!!node.maxAttempts && (
                    <>
                      <dt>{t("viewer.attempts")}</dt>
                      <dd>{node.maxAttempts}</dd>
                    </>
                  )}
                  {node.compensation && (
                    <>
                      <dt>{t("viewer.compensation")}</dt>
                      <dd>{node.compensation}</dd>
                    </>
                  )}
                  {node.when && (
                    <>
                      <dt>{t("viewer.condition")}</dt>
                      <dd>
                        <code>
                          {t("viewer.fieldPath", {
                            from: node.when.from,
                            field: node.when.field,
                          })}
                        </code>
                        <pre>{JSON.stringify(node.when.equals, null, 2)}</pre>
                      </dd>
                    </>
                  )}
                  <dt>{t("viewer.connections")}</dt>
                  <dd>
                    <ul>
                      {diagram.edges
                        .filter(
                          (edge) =>
                            edge.from === node.id || edge.to === node.id,
                        )
                        .map((edge, index) => (
                          <li key={index}>
                            <Button
                              variant="ghost"
                              type="button"
                              className="workflow-connection"
                              onClick={() => selectEdge(connectionId(edge))}
                            >
                              {t("viewer.connection", {
                                from: edge.from,
                                to: edge.to,
                              })}
                            </Button>
                            <small>{t(`viewer.edge.${edge.kind}`)}</small>
                          </li>
                        ))}
                    </ul>
                  </dd>
                </dl>
              )}
            </aside>
          </div>
          <div className="workflow-legend">
            {(["control", "data", "branch"] as const).map((kind) => (
              <span key={kind}>
                <i className={`is-${kind}`} />
                {t(`viewer.edge.${kind}`)}
              </span>
            ))}
          </div>
          <EmptyDescription className="orchestration-empty">
            {t("viewer.projection")}
          </EmptyDescription>
        </>
      )}
    </div>
  );
}
