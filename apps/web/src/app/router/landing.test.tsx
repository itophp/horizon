import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes, matchRoutes } from "react-router";
import { expect, it, vi } from "vitest";
import { router } from "./router";

const profile = vi.hoisted(() => ({
  permissions: [] as string[],
  portal: undefined as string | undefined,
}));
vi.mock("@/features/identity/auth", async (original) => ({
  ...(await original<typeof import("@/features/identity/auth")>()),
  useSession: () => profile,
}));

it.each([
  ["/", [], undefined, "/home"],
  ["/", ["assistant:use"], undefined, "/home"],
  ["/analytics", ["assistant:use"], undefined, "/home"],
  ["/", [], "supplier", "/supplier"],
] as const)(
  "redirects %s with grants %j and portal %s to %s",
  async (path, permissions, portal, expected) => {
    profile.permissions = [...permissions];
    profile.portal = portal;
    const landing = matchRoutes(router.routes, path)?.at(-1)?.route.element;
    render(
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path={path} element={landing} />
          <Route path={expected} element={<div>{expected}</div>} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText(expected)).toBeVisible();
  },
);
