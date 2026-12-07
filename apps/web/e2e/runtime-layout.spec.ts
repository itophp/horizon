import { expect } from "@playwright/test";
import { appearanceTest as test } from "./helpers";

test("the example workflow stack wraps visible actions and releases space for its hidden cancel button", async ({
  page,
}, testInfo) => {
  await page.goto("/example");
  const runtime = page.locator('.protocol-page[data-layout-version="1.1"]');
  const heading = runtime.locator(":scope > .admin-page-heading");
  const root = runtime.locator('[data-layout-id="example-playground"]');
  const toolbar = runtime.locator('[data-layout-id="run-actions"]');
  const basic = toolbar.getByRole("button", { name: "Run basic test" });
  const full = toolbar.getByRole("button", {
    name: "Run full test (with agent)",
  });
  const cancel = toolbar.locator('[data-layout-id="run-cancel-layout"]');
  await expect(basic).toBeVisible();
  await expect(full).toBeVisible();
  await expect(cancel).toHaveCount(1);
  await expect(cancel).toBeHidden();
  await expect(toolbar.getByRole("button")).toHaveCount(2);
  for (const width of [1440, 768, 390]) {
    await page.setViewportSize({ width, height: 900 });
    const gap = width < 768 ? 8 : 12;
    await expect(heading).toHaveCSS("margin-block-end", "0px");
    const [headingBox, rootBox] = await Promise.all([
      heading.boundingBox(),
      root.boundingBox(),
    ]);
    expect(rootBox!.y - headingBox!.y - headingBox!.height).toBeCloseTo(20, 0);
    await expect(root).toHaveCSS("gap", "16px");
    await expect(toolbar).toHaveCSS("display", "flex");
    await expect(toolbar).toHaveCSS("flex-direction", "row");
    await expect(toolbar).toHaveCSS("flex-wrap", "wrap");
    await expect(toolbar).toHaveCSS("gap", gap + "px");
    await toolbar.scrollIntoViewIfNeeded();
    const bounds = await toolbar.evaluate((element) => {
      const rect = element.getBoundingClientRect();
      const [first, second] = Array.from(element.children)
        .filter((item) => item.getClientRects().length > 0)
        .map((item) => item.getBoundingClientRect());
      return {
        top: Math.min(first.top, second.top) - rect.top,
        bottom: rect.bottom - Math.max(first.bottom, second.bottom),
        horizontalGap: second.left - first.right,
        verticalGap: second.top - first.bottom,
        sameRow: Math.abs(second.top - first.top) < 1,
      };
    });
    expect(bounds.top).toBeCloseTo(0, 0);
    expect(bounds.bottom).toBeCloseTo(0, 0);
    expect(bounds.sameRow).toBe(width !== 390);
    expect(
      bounds.sameRow ? bounds.horizontalGap : bounds.verticalGap,
    ).toBeCloseTo(gap, 0);
    await testInfo.attach(`toolbar-${width}`, {
      body: await page.screenshot({
        path: testInfo.outputPath(`toolbar-${width}.png`),
      }),
      contentType: "image/png",
    });
    await testInfo.attach(`geometry-${width}`, {
      body: JSON.stringify(bounds),
      contentType: "application/json",
    });
  }
});
