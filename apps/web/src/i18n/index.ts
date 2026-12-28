import { createInstance } from "i18next";
import { initReactI18next } from "react-i18next";
import {
  resources,
  preferredLanguage,
  storageKey,
  loadPublicLanguage,
  loadConsoleLanguage,
} from "./config";
export const i18n = createInstance();
let requested = preferredLanguage();
let consoleActive = false;
await loadPublicLanguage(requested);
await i18n.use(initReactI18next).init({
  resources,
  lng: requested,
  fallbackLng: "en",
  supportedLngs: ["en", "zh-CN"],
  defaultNS: "common",
  interpolation: { escapeValue: false },
  saveMissing: import.meta.env.DEV,
  missingKeyHandler: (_languages, namespace, key) => {
    console.error(`Missing translation: ${namespace}:${key}`);
  },
});
function syncLanguage(language: string) {
  document.documentElement.lang = language;
}
syncLanguage(i18n.language);
if (!document.title) document.title = i18n.t("admin:brand");
i18n.on("languageChanged", syncLanguage);
export async function prepareConsole() {
  consoleActive = true;
  // If a preference is switching as the shell loads, both the currently
  // rendered and the requested languages must be ready before first paint.
  await loadConsoleLanguage(
    i18n.language === "zh-CN" || requested === "zh-CN" ? "zh-CN" : "en",
  );
}

let revision = 0;
export async function changeLanguage(language: string, persist = true) {
  if (language !== "en" && language !== "zh-CN")
    throw new Error("Unsupported locale");
  const request = ++revision;
  requested = language;
  await loadPublicLanguage(language);
  if (consoleActive) await loadConsoleLanguage(language);
  if (request !== revision) return;
  await i18n.changeLanguage(language);
  if (request !== revision) return;
  if (persist) localStorage.setItem(storageKey, language);
  if (persist)
    window.dispatchEvent(
      new CustomEvent("baseline:preference", {
        detail: { key: "display.language", value: language },
      }),
    );
}
