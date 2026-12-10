import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { readFileSync } from "node:fs";
import { act, render } from "@testing-library/react";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it } from "vitest";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { changeLanguage, i18n } from "@/i18n";
import { RouteDocumentTitle } from "./document-title";

const applications = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];

it("updates the title for static routes, Runtime pages, and language changes", async () => {
  await changeLanguage("en", false);
  const router = createMemoryRouter(
    [
      {
        element: (
          <RouteDocumentTitle
            productName="Example CAM"
            routes={runtimeNavigationFixture(applications).routes}
          />
        ),
        children: [
          { path: "/ai", handle: { titleKey: "ai:title" } },
          { path: "*", handle: { runtimePage: true } },
        ],
      },
    ],
    { initialEntries: ["/ai"] },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <RouterProvider router={router} />
    </I18nextProvider>,
  );

  expect(document.title).toBe("AI workbench · Example CAM");
  await act(() => router.navigate("/knowledge/7"));
  expect(document.title).toBe("Knowledge document · Example CAM");
  await act(() => changeLanguage("zh-CN", false));
  expect(document.title).toBe(
    `${i18n.t("knowledge:detail.title")} · Example CAM`,
  );
  await act(() => router.navigate("/unavailable"));
  expect(document.title).toBe("Example CAM");
  await act(() => router.navigate(-2));
  expect(document.title).toBe("AI 工作台 · Example CAM");
});
