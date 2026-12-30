import { useState } from "react";
import { Link, useMatch, useSearchParams } from "react-router";
import {
  ChartNoAxesCombined,
  ChevronRight,
  Plus,
  RefreshCw,
  Users,
} from "lucide-react";
import { useColumns } from "./columns";
import { ReviewPage } from "./review";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { ErrorBanner } from "@/components/shared/feedback";
import { PageControls } from "@/components/shared/page-controls";
import { DataTable, ListSearch } from "@/features/identity/shared";
import { useConfiguration } from "@/features/governance/runtime";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";

import { Surface, useEmployeeText } from "./aiva";
import { ActionDialog, type Action } from "./launch";
import { PostSetup } from "./forms";
import { RunPage } from "./execution";
import {
  WorkspaceReadOnly,
  home,
  runs,
  useAccess,
  useRecords,
  type PostRow,
  type Run,
  type Suggestion,
} from "./workspace-api";

export function DigitalEmployeeWorkspace({
  props,
  readOnly,
}: ComponentRendererProps) {
  return (
    <WorkspaceReadOnly.Provider value={readOnly}>
      <Workspace view={props.view} />
    </WorkspaceReadOnly.Provider>
  );
}

function Workspace({ view }: { view: unknown }) {
  const label = useEmployeeText();
  const { can } = useAccess();
  const detail = useMatch(runs + "/:id");
  const draft = useMatch(home + "/drafts/:id");
  const runId = Number(detail?.params.id),
    draftId = Number(draft?.params.id);
  return (
    <div className="grid min-w-0 gap-3">
      <nav className="flex flex-wrap gap-1.5" aria-label={label("nav")}>
        {can("post.list") && (
          <Link
            className={buttonVariants({
              variant: view === "employees" ? "secondary" : "ghost",
            })}
            to={home}
          >
            <Users />
            {label("employees")}
          </Link>
        )}
        {can("run.list") && (
          <Link
            className={buttonVariants({
              variant: view === "runs" ? "secondary" : "ghost",
            })}
            to={runs}
          >
            <ChartNoAxesCombined />
            {label("runs")}
          </Link>
        )}
        {view === "review" && can("run.get") && (
          <Link
            className={buttonVariants({ variant: "ghost" })}
            to={runs + "/" + draftId}
          >
            <ChevronRight />
            {label("detail")}
          </Link>
        )}
      </nav>
      {view === "employees" && can("post.list") ? (
        <Listing key="employees" page="employees" />
      ) : view === "runs" && can("run.list") ? (
        <Listing key="runs" page="runs" />
      ) : view === "detail" &&
        Number.isSafeInteger(runId) &&
        runId > 0 &&
        can("run.get") ? (
        <RunPage key={runId} id={runId} />
      ) : view === "review" &&
        Number.isSafeInteger(draftId) &&
        draftId > 0 &&
        can("draft.get") ? (
        <ReviewPage key={draftId} id={draftId} />
      ) : (
        <p role="alert">{label("noAccess")}</p>
      )}
    </div>
  );
}

const postStates = ["all", "enabled", "paused"];
const runStates = [
  "all",
  "queued",
  "running",
  "succeeded",
  "failed",
  "unchanged",
  "cancelled",
];
const noPosts: PostRow[] = [];
const noRuns: Run[] = [];
function Listing({ page }: { page: "employees" | "runs" }) {
  const label = useEmployeeText();

  const { write, can } = useAccess();
  const [params, setParams] = useSearchParams();
  const [dialog, setDialog] = useState<Action>();
  const [proposal, setProposal] = useState<{
    target: string;
    value: Suggestion;
  }>();
  const employee = page === "employees";
  const setup = employee ? params.get("setup") : null;
  const states = employee ? postStates : runStates;
  const state = states.find((item) => params.get("state") === item) ?? "all";
  const keyword = params.get("keyword") ?? "";
  const size = Math.min(
    100,
    Number(useConfiguration().value("display.pageSize", 8)),
  );
  const current = Math.max(
    1,
    Number.parseInt(params.get("page") ?? "1", 10) || 1,
  );
  const input = { page: current, pageSize: size, keyword, state };
  const posts = useRecords("post.list", input, employee && !setup);
  const records = useRecords("run.list", input, !employee);
  const query = employee ? posts : records;
  const consulting = employee
    ? posts.data?.items.find((post) => String(post.id) === params.get("aiva"))
    : undefined;
  const total = query.data?.total;
  const canSetup = employee && write("post.save") && can("agent.list");
  function update(key: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    if (key === "keyword" || key === "state") next.delete("page");
    if (key !== "aiva") next.delete("aiva");
    setParams(next, { replace: key === "keyword" });
  }
  function open(suggestion?: Suggestion) {
    const target = suggestion && consulting ? String(consulting.id) : "new";
    setProposal(suggestion ? { target, value: suggestion } : undefined);
    update("setup", target);
  }
  const { postColumns, runColumns } = useColumns(canSetup, setDialog, update);
  if (setup) {
    const id = Number(setup);
    if (setup !== "new" && (!Number.isSafeInteger(id) || id < 1))
      return <p role="alert">{label("noAccess")}</p>;
    return (
      <PostSetup
        key={setup}
        id={setup === "new" ? undefined : id}
        suggestion={proposal?.target === setup ? proposal.value : undefined}
        close={() => {
          setProposal(undefined);
          update("setup", "");
        }}
      />
    );
  }
  return (
    <Surface
      page={page}
      key={consulting?.id}
      focus={consulting?.name}
      scope={consulting ? { postId: consulting.id } : undefined}
      apply={canSetup ? open : undefined}
    >
      <div className="flex flex-wrap items-center gap-2">
        <ListSearch
          value={keyword}
          serverSearch
          onChange={(text) => update("keyword", text.slice(0, 200))}
        />
        <ChoiceSelect
          aria-label={label("state")}
          value={state}
          onChange={(key) => update("state", key)}
          options={states.map((key) => ({
            value: key,
            label: label("states." + key),
          }))}
        />
        <Button
          type="button"
          variant="outline"
          size="icon"
          aria-label={label("refresh")}
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          <RefreshCw />
        </Button>
        {canSetup && (
          <Button type="button" className="ms-auto" onClick={() => open()}>
            <Plus />
            {label("create")}
          </Button>
        )}
      </div>
      {query.error && (
        <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
      )}
      <Card variant="flush">
        {employee ? (
          <DataTable
            rows={posts.data?.items ?? noPosts}
            columns={postColumns}
            serverPage
            loading={posts.isPending}
            unavailable={posts.isError}
            emptyMessage={label(
              keyword || state !== "all" ? "emptySearch" : "noEmployees",
            )}
          />
        ) : (
          <DataTable
            rows={records.data?.items ?? noRuns}
            columns={runColumns}
            serverPage
            loading={records.isPending}
            unavailable={records.isError}
            emptyMessage={label(
              keyword || state !== "all" ? "emptySearch" : "noRuns",
            )}
          />
        )}
      </Card>
      {total !== undefined && (
        <PageControls
          compact
          summary={label("total", { count: total })}
          current={String(current)}
          previous={{
            label: label("previousPage"),
            onClick: () => update("page", String(current - 1)),
            disabled: current === 1,
          }}
          next={{
            label: label("nextPage"),
            onClick: () => update("page", String(current + 1)),
            disabled: current * size >= total,
          }}
        />
      )}
      {dialog && (
        <ActionDialog {...dialog} close={() => setDialog(undefined)} />
      )}
    </Surface>
  );
}
