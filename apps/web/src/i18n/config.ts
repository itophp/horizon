import { frontendExtensions } from "@/app/plugins/builtins";
import { assertTranslationNamespaces } from "@/app/plugins/registry";
import * as publicEnglish from "./public-en";

type Locale = "en" | "zh-CN";
type Messages = Record<string, object>;
const consoleLanguages = new Set<Locale>();
let publicChineseReady = false;
const translations = frontendExtensions.translations;
// Only the sign-in vocabulary and plugin metadata belong to the public shell.
// Runtime pages can name any console namespace, including through translated
// permissions and the cross-application menu.
export const resources = {
  en: Object.assign({}, ...translations.map((item) => item.en)),
  "zh-CN": Object.assign({}, ...translations.map((item) => item["zh-CN"])),
};
function register(locale: Locale, messages: Messages) {
  assertTranslationNamespaces(
    { en: messages, "zh-CN": messages },
    translations,
  );
  Object.assign(resources[locale], messages);
}
register("en", publicEnglish);

export async function loadPublicLanguage(language: Locale) {
  if (language === "zh-CN" && !publicChineseReady) {
    register(language, await import("./public-zh-CN"));
    publicChineseReady = true;
  }
}

export async function loadConsoleLanguage(language: Locale) {
  // English remains available for the configured i18next fallback.
  const [en, zh] = await Promise.all([
    !consoleLanguages.has("en") && import("./console-en"),
    language === "zh-CN" &&
      !consoleLanguages.has("zh-CN") &&
      import("./console-zh-CN"),
  ]);
  if (en) {
    register("en", en);
    consoleLanguages.add("en");
  }
  if (zh) {
    register("zh-CN", zh);
    consoleLanguages.add("zh-CN");
  }
}
export const storageKey = "baseline.language";
export function preferredLanguage(): Locale {
  const saved = localStorage.getItem(storageKey);
  return saved === "zh-CN" ? saved : "en";
}
