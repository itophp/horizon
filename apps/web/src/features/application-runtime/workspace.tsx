import {
  createContext,
  memo,
  useContext,
  useMemo,
  useLayoutEffect,
  useState,
  type ReactNode,
} from "react";
import {
  UNSAFE_LocationContext,
  useLocation,
  useMatches,
  useOutlet,
  NavigationType,
  type Location,
} from "react-router";
export type WorkspaceInstance = {
  id: string;
  active: boolean;
  retain: () => () => void;
};
const WorkspaceContext = createContext<WorkspaceInstance | null>(null);
export function useWorkspaceInstance() {
  return useContext(WorkspaceContext);
}
export function useWorkspaceActive() {
  return useWorkspaceInstance()?.active ?? true;
}

// A route can temporarily hide part of a retained workspace. Keep in-flight
// writes and drafts mounted, but suspend the same reads and portals as a tab.
export function WorkspacePanel({
  visible,
  className,
  children,
}: {
  visible: boolean;
  className?: string;
  children: ReactNode;
}) {
  const parent = useWorkspaceInstance();
  const [visited, setVisited] = useState(visible);
  if (visible && !visited) setVisited(true);
  const instance = useMemo(
    () => (parent && !visible ? { ...parent, active: false } : parent),
    [parent, visible],
  );
  if (!visited) return null;
  return (
    <div className={className} hidden={!visible}>
      <WorkspaceContext.Provider value={instance}>
        {children}
      </WorkspaceContext.Provider>
    </div>
  );
}

// Editors own their lifetime. Each live editor holds its own release handle,
// including dialogs that share a tab with a list or another editor.
export function useWorkspaceDraft(editing: boolean) {
  const instance = useWorkspaceInstance();
  useLayoutEffect(() => {
    if (editing) return instance?.retain();
  }, [instance, editing]);
}

const recentLimit = 8;
type Tab = {
  id: string;
  workspaceKey: string;
  location: Location;
  outlet: ReactNode;
  keepMounted: boolean | undefined;
};
export function WorkspaceHost() {
  const location = useLocation();
  const outlet = useOutlet();
  const handle = useMatches().at(-1)?.handle;
  // Two routes can present the same mounted editor in different layouts.
  const workspaceKey =
    handle &&
    typeof handle === "object" &&
    "workspaceKey" in handle &&
    typeof handle.workspaceKey === "string"
      ? handle.workspaceKey
      : location.pathname;
  const keepMounted =
    handle &&
    typeof handle === "object" &&
    "keepMounted" in handle &&
    typeof handle.keepMounted === "boolean"
      ? handle.keepMounted
      : undefined;
  const [state, setState] = useState<{ locationKey: string; tabs: Tab[] }>(
    () => ({
      locationKey: location.key,
      tabs: [
        {
          id: crypto.randomUUID(),
          workspaceKey,
          location,
          outlet,
          keepMounted,
        },
      ],
    }),
  );
  const [editors] = useState(() => new Map<string, Set<symbol>>());
  if (state.locationKey !== location.key) {
    const previous = state.tabs.find(
      (tab) => tab.workspaceKey === workspaceKey,
    );
    const current = {
      id: previous?.id ?? crypto.randomUUID(),
      workspaceKey,
      location,
      outlet,
      keepMounted,
    };
    // The active view is last. Only restorable views compete for the recent
    // slots. A route may explicitly opt out (downloads) or retain its editor.
    const candidates = state.tabs.filter(
      (tab) => tab.id !== current.id && tab.keepMounted !== false,
    );
    const pinned = (tab: Tab) =>
      tab.keepMounted === true || editors.has(tab.id);
    const recent = new Set(
      candidates.filter((tab) => !pinned(tab)).slice(1 - recentLimit),
    );
    const tabs = candidates.filter((tab) => pinned(tab) || recent.has(tab));
    setState({ locationKey: location.key, tabs: [...tabs, current] });
  }
  const tabs = state.tabs;
  return (
    <>
      {tabs.map((tab) => (
        <WorkspaceTab
          key={tab.id}
          tab={tab}
          active={tab.workspaceKey === workspaceKey}
          editors={editors}
        />
      ))}
    </>
  );
}
const WorkspaceTab = memo(function WorkspaceTab({
  tab,
  active,
  editors,
}: {
  tab: Tab;
  active: boolean;
  editors: Map<string, Set<symbol>>;
}) {
  const value = useMemo<WorkspaceInstance>(
    () => ({
      id: tab.id,
      active,
      retain: () => {
        const token = Symbol();
        const leases = editors.get(tab.id) ?? new Set<symbol>();
        leases.add(token);
        editors.set(tab.id, leases);
        return () => {
          leases.delete(token);
          if (!leases.size) editors.delete(tab.id);
        };
      },
    }),
    [tab.id, active, editors],
  );
  return (
    <div className="workspace-tab" hidden={!active}>
      <UNSAFE_LocationContext.Provider
        value={{ location: tab.location, navigationType: NavigationType.Pop }}
      >
        <WorkspaceContext.Provider value={value}>
          {tab.outlet}
        </WorkspaceContext.Provider>
      </UNSAFE_LocationContext.Provider>
    </div>
  );
});
