import type { ApiError } from "@/api/client/request";
import { createContext, type ReactNode } from "react";
import type { ListFilterState } from "./list-filter-state";

export const PresentationPermissions = createContext<readonly string[]>([]);
export const PresentationContext = createContext<Record<string, unknown>>({});

export type ProtocolEventPayload = unknown;
export type ProtocolResultReference = { invocationId: string };
export type ProtocolEventOptions = {
  ephemeral?: boolean;
  // A private receipt does not imply that the operation was read-only.
  refreshProviders?: (
    capability: string,
    input: Readonly<Record<string, unknown>>,
  ) => boolean;
  signal?: AbortSignal;
  onResult?: (data: unknown, reference?: ProtocolResultReference) => void;
  onAIResult?: (data: unknown, reference?: ProtocolResultReference) => void;
  onOutcome?: (status: "succeeded" | "failed") => void;
  onError?: (code: string, error?: ApiError) => void;
};

export interface ComponentRendererProps {
  listFilter?: ListFilterState;
  props: Record<string, unknown>;
  data?: unknown;
  dataRefreshing?: boolean;
  dataUnavailable?: boolean;
  filtersReadOnly?: boolean;
  children?: ReactNode;
  dataMap?: Record<string, unknown>;
  readOnly: boolean;
  componentId?: string;
  events?: readonly string[];
  emit: (
    event: string,
    payload?: ProtocolEventPayload,
    options?: ProtocolEventOptions,
  ) => void | Promise<boolean | void>;
}

export type ComponentRenderer = (props: ComponentRendererProps) => ReactNode;

export class ComponentRegistry {
  private components = new Map<string, ComponentRenderer>();

  register(kind: string, version: string, renderer: ComponentRenderer): this {
    const key = `${kind}@${version}`;
    if (this.components.has(key)) {
      throw new Error(`component_already_registered: ${key}`);
    }
    this.components.set(key, renderer);
    return this;
  }

  resolve(kind: string, version: string): ComponentRenderer | undefined {
    return this.components.get(`${kind}@${version}`);
  }

  has(kind: string, version: string): boolean {
    return this.components.has(`${kind}@${version}`);
  }

  get registeredKinds(): string[] {
    return [...this.components.keys()].sort();
  }
}
