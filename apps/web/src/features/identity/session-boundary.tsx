import { Navigate, Outlet, useLocation } from "react-router";
import { AuthProvider, useAuth } from "./auth";
import { Loading } from "@/components/shared/feedback";

export function AuthBoundary() {
  return (
    <AuthProvider>
      <Outlet />
    </AuthProvider>
  );
}

export function RequireSession() {
  const location = useLocation();
  const auth = useAuth();
  if (auth.loading)
    return (
      <div className="auth-loading-page">
        <Loading />
      </div>
    );
  if (!auth.profile)
    return (
      <Navigate
        to="/login"
        state={{ returnTo: location.pathname + location.search }}
        replace
      />
    );
  return <Outlet />;
}
