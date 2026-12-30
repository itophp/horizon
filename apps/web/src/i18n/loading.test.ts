import { afterEach, expect, it, vi } from "vitest";

afterEach(() => {
  localStorage.clear();
  vi.resetModules();
});

it("loads sign-in resources before console namespaces and keeps the English fallback", async () => {
  vi.resetModules();
  localStorage.setItem("baseline.language", "zh-CN");
  const { i18n, prepareConsole, changeLanguage } = await import("./index");
  expect(i18n.language).toBe("zh-CN");
  expect(i18n.hasResourceBundle("zh-CN", "admin")).toBe(true);
  expect(i18n.hasResourceBundle("en", "runtime")).toBe(false);
  expect(i18n.hasResourceBundle("zh-CN", "mail")).toBe(false);
  await prepareConsole();
  for (const lang of ["zh-CN", "en"]) {
    expect(i18n.hasResourceBundle(lang, "runtime")).toBe(true);
    expect(i18n.hasResourceBundle(lang, "mail")).toBe(true);
    expect(i18n.hasResourceBundle(lang, "projects")).toBe(true);
  }
  await changeLanguage("en", false);
  expect(i18n.t("actions.save")).toBe("Save");
  expect(localStorage.getItem("baseline.language")).toBe("zh-CN");
});

it("does not apply an older asynchronous language choice after a later selection", async () => {
  vi.resetModules();
  const { i18n, prepareConsole, changeLanguage } = await import("./index");
  await prepareConsole();
  expect(i18n.hasResourceBundle("zh-CN", "runtime")).toBe(false);
  await Promise.all([changeLanguage("zh-CN"), changeLanguage("en")]);
  expect(i18n.language).toBe("en");
  expect(localStorage.getItem("baseline.language")).toBe("en");
  await changeLanguage("zh-CN");
  expect(i18n.hasResourceBundle("zh-CN", "runtime")).toBe(true);
  expect(i18n.t("actions.save")).toBe("保存");
});
