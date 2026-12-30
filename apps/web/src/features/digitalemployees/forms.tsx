import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  ArrowLeft,
  ArrowRight,
  Bot,
  BriefcaseBusiness,
  Check,
  Play,
  Radar,
  Save,
  ShieldCheck,
  X,
} from "lucide-react";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardHeader,
  CardTitle,
  CardContent,
  CardFooter,
} from "@/components/ui/card";
import { SetupFields } from "./setup-fields";
import { useEmployeeText } from "./labels";
import {
  triggers,
  useRecords,
  useCommand,
  useAccess,
  type Post,
  type SavedPost,
} from "./workspace-api";
import { ActionDialog } from "./launch";
import { AgentTeam } from "./team";

const short = z.string().trim().min(1, "required").max(100);
const long = z.string().trim().min(1, "required").max(500);
const schema = z
  .object({
    name: short,
    role: short,
    goal: long,
    scope: long,
    criteria: long,
    limits: long,
    source: z.string().min(1, "required"),
    events: z.array(z.string()),
    allow: z.array(z.string()),
    deny: z.array(z.string()),
    parameters: z.record(z.string(), z.unknown()).optional(),
    constraints: z
      .record(z.string(), z.record(z.string(), z.unknown()))
      .optional(),
    mode: z.enum(["main", "multi"]),
    agents: z.array(z.string()),
    triggers: z.array(z.enum(triggers)).min(1),
    intervalMinutes: z.number().int().positive().optional(),
    reviewMinutes: z.number().int().positive().optional(),
  })
  .superRefine((value, ctx) => {
    if (value.agents.length < (value.mode === "main" ? 1 : 2))
      ctx.addIssue({ code: "custom", path: ["agents"], message: "agents" });
    if (value.triggers.includes("event") && !value.events.length)
      ctx.addIssue({ code: "custom", path: ["events"], message: "required" });
    if (
      value.triggers.includes("review") &&
      !value.triggers.includes("event") &&
      !value.triggers.includes("interval")
    )
      ctx.addIssue({
        code: "custom",
        path: ["triggers"],
        message: "reviewNeedsTrigger",
      });
    for (const trigger of ["interval", "review"] as const) {
      const field =
        trigger === "interval" ? "intervalMinutes" : "reviewMinutes";
      if (value.triggers.includes(trigger) && !value[field])
        ctx.addIssue({ code: "custom", path: [field], message: "required" });
    }
  });
const steps = [
  {
    key: "job",
    icon: BriefcaseBusiness,
    fields: ["name", "role", "goal", "scope"],
  },
  { key: "team", icon: Bot, fields: ["agents", "mode"] },
  {
    key: "sense",
    icon: Radar,
    fields: [
      "source",
      "events",
      "parameters",
      "triggers",
      "intervalMinutes",
      "reviewMinutes",
    ],
  },
  {
    key: "output",
    icon: ShieldCheck,
    fields: ["criteria", "limits", "allow", "deny", "constraints"],
  },
  { key: "save", icon: Check, fields: [] },
] as const;
type Props = { post?: SavedPost; close: () => void };
export function PostSetup({ id, close }: { id?: number; close: () => void }) {
  const label = useEmployeeText();
  const query = useRecords("post.get", { id }, !!id);
  const access = useAccess();
  if (
    !access.write("post.save") ||
    !access.can("agent.list") ||
    !access.can("source.list") ||
    (id && !access.can("post.get"))
  )
    return <p role="alert">{label("noAccess")}</p>;
  if (id && !query.data)
    return query.error ? (
      <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
    ) : (
      <Loading />
    );
  return <Editor post={id ? query.data : undefined} close={close} />;
}

function Editor({ post, close }: Props) {
  const label = useEmployeeText();
  const access = useAccess();
  const [initial] = useState(post);
  const [step, setStep] = useState(0);
  const [test, setTest] = useState(false);
  const catalog = useRecords("agent.list");
  const save = useCommand("post.save");
  const result = useRecords(
    "post.get",
    { id: save.data?.id },
    !!save.data && test,
  );
  const defaults: Post = {
    name: "",
    role: "",
    goal: "",
    scope: "",
    criteria: "",
    limits: "",
    mode: "multi",
    source: "",
    allow: [],
    deny: [],
    events: [],
    agents: [],
    triggers: [],
  };
  const form = useForm<Post>({
    resolver: zodResolver(schema),
    defaultValues: initial ?? defaults,
  });
  const value = useWatch({ control: form.control });
  const state: Post = {
    ...defaults,
    ...value,
    constraints: form.getValues("constraints"),
  };
  const sources = useRecords(
    "source.list",
    { agents: state.agents },
    state.agents.length > 0 && step >= 2,
  );
  const tools = sources.data?.items ?? [];
  const {
    setValue,
    trigger,
    formState: { errors },
  } = form;
  const current = steps[step];
  const busy = save.isPending || save.isSuccess;
  const updating =
    step >= 2 &&
    state.agents.length > 0 &&
    (sources.isPending || sources.isError);
  async function advance() {
    if (await trigger([...current.fields], { shouldFocus: true }))
      setStep(step + 1);
  }
  const submit = (trial: boolean) =>
    form.handleSubmit(
      (values) => {
        setTest(trial);
        const { constraints, ...postFields } = values;
        const fixed = Object.entries(constraints ?? {}).filter(
          ([, args]) => Object.keys(args).length > 0,
        );
        save.mutate(
          {
            ...postFields,
            ...(fixed.length ? { constraints: Object.fromEntries(fixed) } : {}),
            ...(initial ? { id: initial.id, revision: initial.revision } : {}),
          },
          {
            onSuccess: () => {
              if (!trial) close();
            },
          },
        );
      },
      (issues) => {
        const invalid = steps.findIndex((part) =>
          part.fields.some((field) => issues[field]),
        );
        if (invalid >= 0) setStep(invalid);
      },
    )();
  return (
    <section className="@container grid min-w-0 gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">
          {label(initial ? "edit" : "create")}
        </h2>
        <Button
          type="button"
          variant="outline"
          disabled={save.isPending}
          onClick={close}
        >
          <X />
          {label("close")}
        </Button>
      </div>
      <nav className="flex flex-wrap gap-1" aria-label={label("setup")}>
        {steps.map(({ key, icon: Icon }, index) => (
          <Button
            key={key}
            type="button"
            size="sm"
            variant={step === index ? "default" : "ghost"}
            aria-current={step === index ? "step" : undefined}
            disabled={busy}
            onClick={() => setStep(index)}
          >
            <Icon />
            {label("step." + key)}
          </Button>
        ))}
      </nav>
      <Card>
        <CardHeader>
          <CardTitle>{label("step." + current.key)}</CardTitle>
          <p className="text-sm text-muted-foreground">
            {label("intro." + current.key)}
          </p>
        </CardHeader>
        <CardContent className="grid gap-3">
          {step >= 2 &&
            state.agents.length > 0 &&
            (sources.error ? (
              <ErrorBanner
                error={sources.error}
                onRetry={() => void sources.refetch()}
              />
            ) : (
              sources.isPending && <Loading />
            ))}
          {!updating && (
            <SetupFields
              tools={tools}
              form={form}
              step={step}
              state={state}
              agents={[
                ...(catalog.data?.items ?? []),
                ...(initial?.resolved ?? []),
              ]}
            />
          )}
          {step === 1 && (
            <>
              <AgentTeam
                value={state}
                resolved={initial?.resolved}
                change={(team) => {
                  if (
                    state.agents.length !== team.agents.length ||
                    team.agents.some((ref) => !state.agents.includes(ref))
                  ) {
                    setValue("source", "");
                    setValue("events", []);
                    setValue("allow", []);
                    setValue("deny", []);
                    form.unregister("parameters");
                    form.unregister("constraints");
                  }
                  setValue("mode", team.mode);
                  setValue("agents", team.agents, { shouldValidate: true });
                }}
              />
              {errors.agents && (
                <p role="alert" className="text-sm text-destructive">
                  {label(
                    state.mode === "multi" ? "team.minimum" : "team.required",
                  )}
                </p>
              )}
            </>
          )}
          {step === 4 && (
            <>
              {save.error && <ErrorBanner error={save.error} />}
              {save.isSuccess &&
                test &&
                (result.error ? (
                  <ErrorBanner
                    error={result.error}
                    onRetry={() => void result.refetch()}
                  />
                ) : result.data ? (
                  <ActionDialog
                    post={result.data}
                    action="test"
                    saved
                    dismiss={() => setTest(false)}
                    close={close}
                  />
                ) : (
                  <Loading />
                ))}
            </>
          )}
        </CardContent>
        <CardFooter className="flex flex-wrap justify-end gap-2">
          {step > 0 && (
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={() => setStep(step - 1)}
            >
              <ArrowLeft />
              {label("back")}
            </Button>
          )}
          {step < 4 ? (
            <Button
              type="button"
              disabled={updating}
              onClick={() => void advance()}
            >
              <ArrowRight />
              {label("next")}
            </Button>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={busy || updating}
                onClick={() => void submit(false)}
              >
                <Save />
                {label("save")}
              </Button>
              {access.invokeAI("run.start") &&
                access.can("post.get") &&
                access.can("run.get") && (
                  <Button
                    type="button"
                    disabled={busy || updating}
                    onClick={() => void submit(true)}
                  >
                    <Play />
                    {label("saveTest")}
                  </Button>
                )}
            </>
          )}
        </CardFooter>
      </Card>
    </section>
  );
}
