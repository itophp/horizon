import { useLayoutEffect } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { ApiError } from "@/api/client/request";
import {
  runtimeHomeLayoutSchema,
  runtimeHomeProposalSchema,
  runtimeHomeWidgetDataSchema,
  type RuntimeHomeLayout,
  type RuntimeHomeSlot,
  type RuntimeHomeWidget,
  type RuntimeHomeWidgetData,
} from "@/api/generated/runtime";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import {
  useSession,
  type AuthenticatedProfile,
} from "@/features/identity/auth";
import { runtimeRead, runtimeSave } from "@/lib/capabilities";

export type HomeLayout = RuntimeHomeLayout;
export type HomeWidget = RuntimeHomeWidget;
export type HomeSlot = RuntimeHomeSlot;
export type HomeWidgetData = RuntimeHomeWidgetData;

export function homeScope(session: AuthenticatedProfile) {
  return [
    // Installing, disabling or publishing an app invalidates runtime-* keys.
    "runtime-home",
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId,
    session.portal,
    session.authorizationVersion,
  ] as const;
}

export function useHomeLayout(editing: boolean) {
  const session = useSession();
  const active = useWorkspaceActive();
  const client = useQueryClient();
  useLayoutEffect(() => {
    // Disabling queries stops polling but does not abort an in-flight read.
    if (!active) void client.cancelQueries({ queryKey: homeScope(session) });
  }, [active, client, session]);
  return useQuery({
    queryKey: [...homeScope(session), "layout"],
    queryFn: async ({ signal }) =>
      runtimeHomeLayoutSchema.parse(
        await runtimeRead("navigation.home.read", {}, signal, "1.0.0"),
      ),
    enabled: active,
    retry: false,
    staleTime: 15_000,
    refetchOnWindowFocus: "always",
    refetchInterval: editing ? 15_000 : 60_000,
  });
}

export function useWidgetData(widget: HomeWidget) {
  const session = useSession();
  return useQuery({
    queryKey: [...homeScope(session), "widget", widget.key, widget.version],
    queryFn: async ({ signal }) =>
      runtimeHomeWidgetDataSchema.parse(
        await runtimeRead(
          "navigation.home.widget",
          { key: widget.key, version: widget.version },
          signal,
          "1.0.0",
        ),
      ),
    enabled: useWorkspaceActive(),
    retry: false,
    gcTime: 0,
    refetchInterval: 60000,
  });
}

const receipt = z.object({ revision: z.string() }).strict();
export function useSaveHome() {
  const session = useSession();
  const client = useQueryClient();
  const queryKey = [...homeScope(session), "layout"];
  const refresh = () => client.invalidateQueries({ queryKey, exact: true });
  return useMutation({
    mutationFn: async ({
      revision,
      items,
      operationKey,
    }: {
      revision: string;
      items: HomeSlot[];
      operationKey: string;
    }) => {
      const result = await runtimeSave(
        "navigation.home.save",
        { revision, items },
        operationKey,
      );
      if (result.status !== "succeeded")
        throw new ApiError("approval_required", 409);
      return receipt.parse(result.data);
    },
    retry: false,
    onSuccess: refresh,
    onError: (error) => {
      if (
        error instanceof ApiError &&
        ["conflict", "forbidden"].includes(error.code)
      )
        return refresh();
    },
  });
}

export async function requestHomeProposal(
  question: string,
  revision: string,
  signal: AbortSignal,
) {
  return runtimeHomeProposalSchema.parse(
    await runtimeRead(
      "navigation.home.propose",
      { question, revision },
      signal,
      "1.0.0",
    ),
  );
}
