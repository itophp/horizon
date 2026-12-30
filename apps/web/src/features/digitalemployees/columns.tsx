import { Link } from "react-router";
import {
  Bot,
  FileCheck2,
  Inbox,
  Pause,
  Pencil,
  Play,
  TestTubeDiagonal,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import { RowActions, type AdminColumn } from "@/features/identity/shared";
import { formatMoment } from "@/lib/capability";
import { AgentLabel, useEmployeeText } from "./aiva";
import { Status, useDuration } from "./execution";
import {
  runs,
  draftUrl,
  useAccess,
  type PostRow,
  type Run,
} from "./workspace-api";
import type { Action } from "./launch";
export function useColumns(
  canSetup: boolean,
  setDialog: (action: Action) => void,
  update: (key: string, value: string) => void,
) {
  const label = useEmployeeText();
  const { i18n } = useTranslation();
  const duration = useDuration();
  const { can, write, invokeAI } = useAccess();
  const actions = (post: PostRow) => {
    const list = [];
    if (canSetup && can("post.get"))
      list.push({
        label: label("edit"),
        icon: <Pencil />,
        onClick: () => update("setup", String(post.id)),
      });
    if (invokeAI("aiva.ask") && can("post.get") && can("agent.list"))
      list.push({
        label: label("aiva.inspect"),
        icon: <Bot />,
        onClick: () => update("aiva", String(post.id)),
      });
    const run = invokeAI("run.start") && can("run.get");
    if (run)
      list.push({
        label: label("actions.test"),
        icon: <TestTubeDiagonal />,
        onClick: () => setDialog({ post, action: "test" }),
      });
    if (post.enabled) {
      if (run && post.triggers.includes("manual"))
        list.push({
          label: label("actions.manual"),
          icon: <Play />,
          onClick: () => setDialog({ post, action: "manual" }),
        });
      if (run && post.triggers.some((item) => item !== "manual"))
        list.push({
          label: label("actions.event"),
          icon: <Inbox />,
          onClick: () => setDialog({ post, action: "event" }),
        });
      if (write("post.pause"))
        list.push({
          label: label("actions.pause"),
          icon: <Pause />,
          onClick: () => setDialog({ post, action: "pause" }),
        });
    } else if (invokeAI("post.enable") && can("run.start"))
      list.push({
        label: label("actions.enable"),
        icon: <Play />,
        onClick: () => setDialog({ post, action: "enable" }),
      });
    return <RowActions actions={list} />;
  };
  const name = (row: Run | PostRow) => (
    <div className="grid gap-1 text-left wrap-anywhere">
      <strong className="font-medium">{row.name}</strong>
      <small className="text-muted-foreground">{row.role}</small>
      {!("trigger" in row) && (
        <small className="text-muted-foreground">
          {label("revision", { value: row.revision })}
        </small>
      )}
    </div>
  );
  const postColumns: AdminColumn<PostRow>[] = [
    { id: "name", header: label("name"), cell: name },
    {
      id: "mode",
      header: label("mode"),
      cell: (row) => (
        <div className="grid gap-1 text-left">
          <span className="text-xs text-muted-foreground">
            {label("collaboration." + row.mode)}
          </span>
          {row.agents.map((agent) => (
            <span key={agent.ref}>
              <AgentLabel agent={agent} />
            </span>
          ))}
        </div>
      ),
    },
    {
      id: "triggers",
      header: label("step.sense"),
      cell: (row) => (
        <div className="grid gap-1">
          {row.triggers.map((item) => (
            <span key={item}>{label("triggers." + item)}</span>
          ))}
        </div>
      ),
    },
    {
      id: "state",
      header: label("state"),
      cell: (row) => <Status state={row.enabled ? "enabled" : "paused"} />,
    },
    { id: "actions", header: label("commands"), cell: actions },
  ];
  const runColumns: AdminColumn<Run>[] = [
    {
      id: "name",
      header: label("name"),
      cell: (row) =>
        can("run.get") ? (
          <Link
            to={runs + "/" + row.id}
            className="text-primary hover:underline"
          >
            {name(row)}
          </Link>
        ) : (
          name(row)
        ),
    },
    {
      id: "trigger",
      header: label("trigger"),
      cell: (row) => (
        <div className="grid gap-1">
          <span>{label("triggers." + row.trigger)}</span>
          <small>{formatMoment(i18n.language, row.createdAt)}</small>
        </div>
      ),
    },
    {
      id: "agents",
      header: label("called"),
      cell: (row) =>
        row.agents.length ? (
          <div className="grid gap-1">
            {row.agents.map((agent) =>
              can("run.get") ? (
                <Link
                  className="flex items-center gap-1 text-primary hover:underline"
                  key={agent.ref}
                  to={
                    runs +
                    "/" +
                    row.id +
                    "?" +
                    new URLSearchParams({ agent: agent.ref })
                  }
                >
                  <Bot className="size-3" />
                  <AgentLabel agent={agent} />
                </Link>
              ) : (
                <AgentLabel key={agent.ref} agent={agent} />
              ),
            )}
          </div>
        ) : (
          label("notCalled")
        ),
    },
    {
      id: "state",
      header: label("state"),
      cell: (row) => (
        <div className="grid justify-items-start gap-1">
          <Status state={row.state} />
          <small>{duration(row.elapsedMs)}</small>
        </div>
      ),
    },
    {
      id: "outputs",
      header: label("outputs"),
      cell: (row) =>
        row.hasDraft && can("draft.get") ? (
          <Link
            className="inline-flex items-center gap-1 text-primary hover:underline"
            to={draftUrl(row.id)}
          >
            <FileCheck2 className="size-3" />
            {label("one")}
          </Link>
        ) : row.hasDraft ? (
          1
        ) : (
          0
        ),
    },
  ];

  return { postColumns, runColumns };
}
