import {
  Fragment,
  createContext,
  useContext,
  useEffect,
  useRef,
  type PropsWithChildren,
} from "react";
import { useQuery, useQueryClient, type Query } from "@tanstack/react-query";
import {
  identityCompleteFederation,
  identityCompleteSaml,
  identityLogout,
  identityRefreshSession,
  identitySelectSignInIdentity,
  identityMe,
  getIdentityMeQueryKey,
  type identityMeResponse,
} from "@/api/generated/baseline";
import type {
  CompleteFederationRequestBody,
  CompleteSamlRequestBody,
  LoginRequestBody,
  RefreshSessionRequestBody,
  SessionProfile,
} from "@/api/generated/models";
import { ApiError, setCSRFToken } from "@/api/client/request";
import { runtimeNavigationOptions } from "@/features/application-runtime/catalog";
import { runtimeIdentity } from "@/features/application-runtime/protocol/runtime-invalidation";
import { applicationLogin } from "./application-authentication";
import { clearConsoleMenus, consoleMenuScope } from "./console-menu-scope";

export type AuthenticatedProfile = SessionProfile & {
  account: NonNullable<SessionProfile["account"]>;
};

interface AuthValue {
  profile: AuthenticatedProfile | undefined;
  loginOnly?: boolean;
  loading: boolean;
  error: unknown;
  signIn: (data: LoginRequestBody, application?: string) => Promise<void>;
  finishFederation: (
    data: CompleteFederationRequestBody,
  ) => Promise<string | undefined>;
  finishSaml: (data: CompleteSamlRequestBody) => Promise<string | undefined>;
  signOut: () => Promise<void>;
  selectSignInIdentity: (identityBindingId?: string) => Promise<SessionProfile>;
  refresh: () => Promise<void>;
  renewSession?: (
    input: RefreshSessionRequestBody,
    signal: AbortSignal,
  ) => Promise<void>;
}
const AuthContext = createContext<AuthValue | null>(null);

function verified(session?: SessionProfile): session is AuthenticatedProfile {
  return !!session?.account;
}
function authority(session?: SessionProfile) {
  return verified(session)
    ? runtimeIdentity(session)
    : session
      ? "login"
      : "anonymous";
}
function revokeTools() {
  window.dispatchEvent(new Event("baseline:webmcp-revoke"));
}

export function AuthProvider({ children }: PropsWithChildren) {
  const client = useQueryClient();
  const meKey = getIdentityMeQueryKey();
  const operation = useRef<AbortController | null>(null);
  useEffect(() => () => operation.current?.abort(), []);
  function beginOperation() {
    operation.current?.abort();
    operation.current = new AbortController();
    return operation.current.signal;
  }
  function currentSession() {
    const result = client.getQueryData<identityMeResponse>(meKey);
    return result?.status === 200 ? result.data : undefined;
  }
  function discardPrivateData(previous?: SessionProfile) {
    revokeTools();
    if (previous) clearConsoleMenus(consoleMenuScope(previous));
    const privateQueries = {
      predicate: (item: Query) => item.queryKey[0] !== meKey[0],
    };
    void client.cancelQueries(privateQueries);
    client.removeQueries(privateQueries);
  }
  function forgetSession(previous?: SessionProfile) {
    discardPrivateData(previous);
    setCSRFToken("");
    // A failed refetch otherwise keeps the last successful Me result, even
    // through a subsequent network error.
    client.setQueryData<identityMeResponse>(meKey, {
      data: { code: "unauthenticated" },
      status: 401,
      headers: new Headers(),
    });
  }
  // The token is stored here, before the profile is published: every capability
  // call is a POST and needs the nonce, and a reload must not race it.
  const query = useQuery({
    queryKey: meKey,
    queryFn: async ({ signal }) => {
      const previous = currentSession();
      let response: identityMeResponse;
      try {
        response = await identityMe({ signal });
        signal.throwIfAborted();
        if (response.status !== 200)
          throw new ApiError(response.data.code, response.status);
      } catch (error) {
        if (
          !signal.aborted &&
          previous &&
          error instanceof ApiError &&
          (error.status === 401 || error.status === 403)
        ) {
          operation.current?.abort();
          forgetSession(previous);
        }
        throw error;
      }
      if (previous && authority(previous) !== authority(response.data)) {
        operation.current?.abort();
        discardPrivateData(previous);
      } else if (previous && previous.csrfToken !== response.data.csrfToken) {
        revokeTools();
      }
      setCSRFToken(response.data.csrfToken);
      return response;
    },
    select: (response: identityMeResponse) =>
      response.status === 200 ? response.data : undefined,
    retry: false,
    staleTime: 60000,
    refetchOnWindowFocus: true,
    refetchInterval: 30000,
  });
  const session = query.data;
  const profile = verified(session) ? session : undefined;
  const loginOnly = !!session && !session.account;
  useEffect(() => {
    const refresh = () => {
      void client.invalidateQueries({ queryKey: getIdentityMeQueryKey() });
    };
    window.addEventListener("baseline:unauthenticated", refresh);
    return () =>
      window.removeEventListener("baseline:unauthenticated", refresh);
  }, [client]);
  const signIn = async (data: LoginRequestBody, application?: string) => {
    const signal = beginOperation();
    const response = await applicationLogin(application, data, { signal });
    signal.throwIfAborted();
    if (response.status !== 200)
      throw new ApiError("unauthenticated", response.status);
    publishSession(response.data.profile, response.headers);
  };
  const publishSession = (
    next: SessionProfile,
    headers: Headers,
    renewal = false,
  ) => {
    void client.cancelQueries({ queryKey: meKey });
    const previous = currentSession();
    const unchanged =
      renewal && verified(previous) && authority(previous) === authority(next);
    if (unchanged) revokeTools();
    else discardPrivateData(previous);
    setCSRFToken(next.csrfToken);
    client.setQueryData<identityMeResponse>(meKey, {
      data: next,
      status: 200,
      headers,
    });
    if (verified(next) && !unchanged)
      void client.prefetchQuery(runtimeNavigationOptions(next));
  };
  const signOut = async () => {
    const signal = beginOperation();
    revokeTools();
    void client.cancelQueries();
    await identityLogout({ signal });
    signal.throwIfAborted();
    void client.cancelQueries({ queryKey: meKey });
    forgetSession(currentSession());
  };
  return (
    <AuthContext.Provider
      value={{
        profile,
        loginOnly,
        loading: query.isPending,
        error: query.error,
        signIn,
        finishFederation: async (data) => {
          const signal = beginOperation();
          const response = await identityCompleteFederation(data, { signal });
          signal.throwIfAborted();
          if (response.status !== 200)
            throw new ApiError("unauthenticated", response.status);
          if (response.data.profile)
            publishSession(response.data.profile, response.headers);
          else if (!response.data.linkProof)
            throw new ApiError("unauthenticated", 401);
          return response.data.linkProof;
        },
        finishSaml: async (data) => {
          const signal = beginOperation();
          const response = await identityCompleteSaml(data, { signal });
          signal.throwIfAborted();
          if (response.status !== 200)
            throw new ApiError("unauthenticated", response.status);
          if (response.data.profile)
            publishSession(response.data.profile, response.headers);
          else if (!response.data.linkProof)
            throw new ApiError("unauthenticated", 401);
          return response.data.linkProof;
        },
        signOut,
        renewSession: async (input, signal) => {
          const renewal = AbortSignal.any([signal, beginOperation()]);
          const response = await identityRefreshSession(input, {
            signal: renewal,
          });
          renewal.throwIfAborted();
          if (response.status !== 200)
            throw new ApiError("forbidden", response.status);
          publishSession(response.data.profile, response.headers, true);
        },
        selectSignInIdentity: async (identityBindingId) => {
          const signal = beginOperation();
          revokeTools();
          await client.cancelQueries();
          signal.throwIfAborted();
          const response = await identitySelectSignInIdentity(
            { identityBindingId },
            { signal },
          );
          signal.throwIfAborted();
          if (response.status !== 200)
            throw new ApiError("forbidden", response.status);
          publishSession(response.data, response.headers);
          return response.data;
        },
        refresh: async () => {
          await client.invalidateQueries({ queryKey: meKey });
        },
      }}
    >
      <Fragment key={authority(session)}>{children}</Fragment>
    </AuthContext.Provider>
  );
}
export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) throw new Error("AuthProvider is required");
  return value;
}
export function useSession() {
  const { profile } = useAuth();
  if (!profile) throw new Error("A verified session is required");
  return profile;
}
export function usePermission(permission: string) {
  return useSession().permissions.includes(permission);
}
