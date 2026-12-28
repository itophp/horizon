import { createContext, useContext, type ComponentProps } from "react";
import type { RuntimeInvocationReference } from "@/api/generated/models";
import type { PageHeading } from "@/components/shared/page-heading";
import type { ApplicationV3 } from "./types";

export type RuntimePageHeading = Pick<
  ComponentProps<typeof PageHeading>,
  "parents" | "children" | "includeHome"
>;

export type ProtocolRuntimeContextValue = {
  application: ApplicationV3;
  pageId: string;
  identity: string;
  correlationId: string;
  readOnly: boolean;
  invocation?: RuntimeInvocationReference;
  heading?: RuntimePageHeading;
};

export const ProtocolRuntimeContext =
  createContext<ProtocolRuntimeContextValue | null>(null);

export function useProtocolRuntime() {
  const value = useContext(ProtocolRuntimeContext);
  if (!value) throw new Error("runtime_context_invalid");
  return value;
}
