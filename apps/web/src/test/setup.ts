import "@testing-library/jest-dom/vitest";
import { afterEach } from "vitest";
import { cleanup } from "@testing-library/react";
import { prepareConsole } from "@/i18n";
import { loadConsoleLanguage, loadPublicLanguage } from "@/i18n/config";

// Component tests mount console features directly, outside the router.
await Promise.all([
  prepareConsole(),
  loadPublicLanguage("zh-CN"),
  loadConsoleLanguage("zh-CN"),
]);
afterEach(cleanup);
