import { useState } from "react";
import { PublishLead } from "./publish";
import {
  ArrowDown,
  ArrowUp,
  Bot,
  Check,
  CirclePlus,
  Network,
  Plus,
  X,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { ListSearch } from "@/features/identity/shared";
import { AgentLabel, useEmployeeText } from "./aiva";
import { useAccess, useRecords, type Post, type Agent } from "./workspace-api";

type Team = Pick<Post, "agents" | "mode">;
export function AgentTeam({
  value,
  resolved,
  change,
  instruction,
  setInstruction,
}: {
  value: Team;
  resolved?: Agent[];
  change: (team: Team) => void;
  instruction: string;
  setInstruction: (value: string) => void;
}) {
  const label = useEmployeeText();
  const access = useAccess();
  const [search, setSearch] = useState("");
  const [creating, setCreating] = useState(
    Boolean(instruction) && value.agents.length === 0 && access.publish,
  );
  const { mode, agents } = value;
  const catalog = useRecords("agent.list");
  const options = useRecords("agent.list", search ? { keyword: search } : {});
  const remove = (item: string) =>
    change({ mode, agents: agents.filter((ref) => ref !== item) });
  const move = (i: number, index: number) => {
    const next = agents.slice();
    next.splice(index, 0, ...next.splice(i, 1));
    change({ mode, agents: next });
  };
  const actions = [
    {
      kind: "multi",
      icon: Network,
      choose: () => {
        setCreating(false);
        change({ mode: "multi", agents });
      },
    },
    {
      kind: "main",
      icon: Bot,
      choose: () => {
        setCreating(false);
        change({ mode: "main", agents });
      },
    },
    ...(access.publish
      ? [{ kind: "create", icon: CirclePlus, choose: () => setCreating(true) }]
      : []),
  ];
  const kind = creating ? "create" : mode;
  if (!access.can("agent.list")) return <p role="alert">{label("noAccess")}</p>;
  return (
    <div className="grid min-w-0 gap-3">
      <div className="flex flex-wrap gap-1.5">
        {actions.map(({ kind: key, icon: Icon, choose }) => (
          <Button
            type="button"
            key={key}
            variant={kind === key ? "default" : "outline"}
            aria-pressed={kind === key}
            onClick={choose}
          >
            <Icon />
            {label("modes." + key)}
          </Button>
        ))}
      </div>
      <p className="text-sm leading-relaxed text-muted-foreground">
        {label("modeHelp." + kind)}
      </p>
      {creating && (
        <PublishLead
          key={instruction}
          instruction={instruction}
          published={(agent) => {
            if (agent)
              change({
                mode: "main",
                agents: [
                  agent.ref,
                  ...agents.filter((ref) => ref !== agent.ref),
                ],
              });
            setCreating(false);
            setInstruction("");
          }}
        />
      )}
      <div className="grid gap-3 @[680px]:grid-cols-2">
        <div className="grid content-start gap-2">
          <Label>{label("team.selected")}</Label>
          {catalog.error ? (
            <ErrorBanner
              error={catalog.error}
              onRetry={() => void catalog.refetch()}
            />
          ) : catalog.isPending ? (
            <Loading />
          ) : agents.length === 0 ? (
            <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
              {label("team.empty")}
            </p>
          ) : (
            agents.map((ref, index) => {
              const agent =
                catalog.data.items.find((item) => item.ref === ref) ??
                resolved?.find((item) => item.ref === ref);
              return (
                <div
                  key={ref}
                  className="flex flex-wrap items-center gap-1 rounded-lg border p-2"
                >
                  <div className="min-w-0 flex-1 text-sm wrap-anywhere">
                    <p className="text-xs text-muted-foreground">
                      {label(
                        mode === "multi"
                          ? "team.sequence"
                          : index === 0
                            ? "team.lead"
                            : "team.helper",
                        { number: index + 1 },
                      )}
                    </p>
                    <span className={agent ? "" : "text-destructive"}>
                      <AgentLabel agent={agent} />
                    </span>
                  </div>
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="outline"
                    aria-label={label("team.up", { number: index + 1 })}
                    disabled={!index}
                    onClick={() => move(index, index - 1)}
                  >
                    <ArrowUp />
                  </Button>
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="outline"
                    aria-label={label("team.down", { number: index + 1 })}
                    disabled={index === agents.length - 1}
                    onClick={() => move(index, index + 1)}
                  >
                    <ArrowDown />
                  </Button>
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-label={label("team.remove", { number: index + 1 })}
                    onClick={() => remove(ref)}
                  >
                    <X />
                  </Button>
                </div>
              );
            })
          )}
        </div>
        <div className="grid min-w-0 content-start gap-2">
          <Label>{label("team.available")}</Label>
          <ListSearch
            value={search}
            onChange={(text) => setSearch(text.slice(0, 200))}
            serverSearch
          />
          <div className="grid max-h-64 gap-1 overflow-y-auto">
            {options.error ? (
              <ErrorBanner
                error={options.error}
                onRetry={() => void options.refetch()}
              />
            ) : options.isPending ? (
              <Loading />
            ) : options.data.items.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {label("team.none")}
              </p>
            ) : (
              options.data.items.map((agent) => {
                const selected = agents.includes(agent.ref);
                return (
                  <Button
                    key={agent.ref}
                    type="button"
                    variant={selected ? "secondary" : "outline"}
                    aria-pressed={selected}
                    className="h-auto justify-start py-2 text-left wrap-anywhere whitespace-normal"
                    onClick={() =>
                      selected
                        ? remove(agent.ref)
                        : change({ mode, agents: [...agents, agent.ref] })
                    }
                  >
                    {selected ? <Check /> : <Plus />}
                    <AgentLabel agent={agent} />
                  </Button>
                );
              })
            )}
          </div>
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{label("team.allowed")}</p>
    </div>
  );
}
