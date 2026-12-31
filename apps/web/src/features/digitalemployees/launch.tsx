import { flushSync } from "react-dom";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { useNavigate } from "react-router";
import { Play, X, Pause, Trash2 } from "lucide-react";
import { EditorDialog } from "@/components/shared/editor-dialog";
import { ErrorBanner } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import { useEmployeeText } from "./labels";
import {
  runs,
  useCommand,
  useAccess,
  type PostRow,
  type Start,
} from "./workspace-api";

export type Action = {
  post: Pick<PostRow, "id" | "name" | "revision" | "enabled" | "triggers">;
  action: Start["trigger"] | "enable" | "pause" | "remove";
};
export function ActionDialog({
  post,
  action,
  close,
  dismiss,
  saved = false,
}: { close: () => void; dismiss?: () => void; saved?: boolean } & Action) {
  const { invokeAI, write } = useAccess();
  const label = useEmployeeText();
  const navigate = useNavigate();
  const active = useWorkspaceActive();
  const change =
    action === "enable" || action === "pause" || action === "remove";
  const update = useCommand(
    action === "enable"
      ? "post.enable"
      : action === "remove"
        ? "post.remove"
        : "post.pause",
  );
  const start = useCommand("run.start");
  const busy = update.isPending || start.isPending;
  const allowed = change
    ? action === "enable"
      ? invokeAI("post.enable") && invokeAI("run.start")
      : write("post." + action)
    : invokeAI("run.start") &&
      (action === "test" || (post.enabled && post.triggers.includes("manual")));
  function submit() {
    if (!allowed || busy) return;
    const request = { id: post.id, revision: post.revision };
    if (change) update.mutate(request, { onSuccess: close });
    else
      start.mutate(
        { ...request, trigger: action },
        {
          onSuccess: (result) => {
            // WorkspaceHost retains inactive routes. Unmount the portalled
            // dialog in its owner before switching to the execution tab.
            flushSync(dismiss ?? close);
            void navigate(runs + "/" + result.id);
          },
        },
      );
  }
  return (
    <EditorDialog
      open={active}
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
      title={label("do." + action, { name: post.name })}
      description={label("help." + action)}
    >
      {saved && <p role="status">{label("saved")}</p>}
      <div className="grid min-w-0 gap-3">
        {(start.error || update.error) && (
          <ErrorBanner error={start.error || update.error} />
        )}
        <div className="flex flex-wrap justify-end gap-1.5">
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            <X />
            {label("cancel")}
          </Button>
          <Button
            type="button"
            variant={action === "remove" ? "destructive" : "default"}
            onClick={submit}
            disabled={!allowed || busy}
          >
            {action === "remove" ? (
              <Trash2 />
            ) : action === "pause" ? (
              <Pause />
            ) : (
              <Play />
            )}
            {label("actions." + action)}
          </Button>
        </div>
      </div>
    </EditorDialog>
  );
}
