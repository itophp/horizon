import { expect } from "@playwright/test";
import { appearanceTest as test } from "./helpers";

test.describe.configure({ mode: "default" });

for (const [language, theme] of [
  ["en", "dark"],
  ["zh-CN", "light"],
]) {
  test.describe(`${language} ${theme}`, () => {
    test.use({ appearance: { language, theme } });
    test("loads the usage report from its Runtime definition and opens model requests", async ({
      page,
    }, testInfo) => {
      const summary = page.waitForResponse(
        "**/api/capabilities/ai.usage.summary",
      );
      await page.goto("/ai/usage?zone=UTC");
      await expect(page.locator("html")).toHaveAttribute("lang", language);
      await expect(page.locator("html")).toHaveCSS("color-scheme", theme);
      expect((await (await summary).json()).status).toBe("succeeded");
      const filters = page.locator('[data-layout-id="usage-filters-layout"]');
      await expect(
        filters.getByRole("combobox", { name: /^(Date range|时间范围)$/ }),
      ).toBeVisible();
      for (const width of [1440, 768, 390]) {
        await page.setViewportSize({ width, height: 900 });
        const tabs = page.getByRole("tablist", {
          name: /^(Agent usage|Agent 消耗统计)$/,
        });
        await expect(tabs).toBeVisible();
        const panel = page.getByRole("tabpanel");
        await expect(panel).toBeVisible();
        const [listBox, panelBox] = await Promise.all([
          tabs.boundingBox(),
          panel.boundingBox(),
        ]);
        expect(panelBox!.y - listBox!.y - listBox!.height).toBeCloseTo(16, 0);
        const bounds = await tabs.evaluate((list) => {
          const box = list.getBoundingClientRect();
          return {
            height: box.height,
            tabs: Array.from(list.querySelectorAll('[role="tab"]'), (tab) => {
              const rect = tab.getBoundingClientRect();
              return {
                label: tab.textContent,
                left: rect.left - box.left,
                right: box.right - rect.right,
                top: rect.top - box.top,
                bottom: box.bottom - rect.bottom,
              };
            }),
          };
        });
        expect(bounds.tabs).toHaveLength(4);
        for (const { label, left, right, top, bottom } of bounds.tabs)
          expect(
            Math.min(left, right, top, bottom),
            `${label} outside tab list at ${width}px`,
          ).toBeGreaterThanOrEqual(-0.5);
        await testInfo.attach(`usage-tab-bounds-${width}`, {
          body: JSON.stringify(bounds),
          contentType: "application/json",
        });
        expect(
          await filters.evaluate(
            (element) => element.scrollWidth - element.clientWidth,
          ),
        ).toBeLessThanOrEqual(1);
        await testInfo.attach(`usage-overview-${width}`, {
          body: await page.screenshot({
            path: testInfo.outputPath(`usage-overview-${width}.png`),
          }),
          contentType: "image/png",
        });
      }
      const list = page.waitForResponse("**/api/capabilities/ai.usage.list");
      await page
        .getByRole("tab", { name: /^(Model requests|模型请求明细)$/ })
        .click();
      expect((await (await list).json()).status).toBe("succeeded");
      await expect(page).toHaveURL(/view=requestsTab/);
      await expect(
        page.locator('[data-layout-id="usage-requests-layout"]'),
      ).toBeVisible();
    });
  });
}
