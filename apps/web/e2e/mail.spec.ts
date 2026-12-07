import { expect } from "@playwright/test";
import { appearanceTest as test } from "./helpers";

test.describe.configure({ mode: "default" });

for (const [language, theme] of [
  ["en", "dark"],
  ["zh-CN", "light"],
]) {
  test.describe(`${language} ${theme}`, () => {
    test.use({ appearance: { language, theme } });
    test("keeps the inbox filter bar separated from its results on desktop and mobile", async ({
      page,
    }, testInfo) => {
      await page.goto("/mail");
      await expect(page.locator("html")).toHaveAttribute("lang", language);
      await expect(page.locator("html")).toHaveCSS("color-scheme", theme);
      const filters = page.getByRole("group", { name: /^(Filters|筛选)$/ });
      const inbox = page.getByRole("region", { name: /^(Inbox|收件箱)$/ });
      await expect(
        filters.getByRole("textbox", { name: /^(From|发件人)$/ }),
      ).toBeVisible();
      await expect(
        inbox.getByText(/^(No messages in your inbox|收件箱暂无邮件)$/),
      ).toBeVisible();

      for (const width of [1440, 768, 390]) {
        await page.setViewportSize({ width, height: 900 });
        await expect
          .poll(async () => {
            const [bar, panel] = await Promise.all([
              filters.boundingBox(),
              inbox.boundingBox(),
            ]);
            return bar && panel ? panel.y - (bar.y + bar.height) : -1;
          })
          .toBeCloseTo(12, 0);
        await testInfo.attach(`inbox-${width}`, {
          body: await page.screenshot({
            path: testInfo.outputPath(`inbox-${width}.png`),
          }),
          contentType: "image/png",
        });
      }
    });
  });
}
