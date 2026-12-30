import { defineConfig } from "vitest/config";
import { loadEnv, normalizePath, type Plugin } from "vite";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

const localPath = (path: string) =>
  fileURLToPath(new URL(path, import.meta.url));

// Scope mobile renderers to the shared Runtime registry and its control
// imports. Event projection, data loading and dispatch stay in Runtime.
function mobileControls(): Plugin {
  const root = normalizePath(localPath("../web/src/features/"));
  const fields = localPath("./src/approval/form-controls.tsx");
  return {
    name: "mobile-controls",
    enforce: "pre",
    resolveId(source, importer) {
      if (!importer) return;
      const path = normalizePath(importer);
      if (!path.startsWith(root)) return;
      const feature = path.slice(root.length);
      const control = normalizePath(source).replace(/\.tsx$/, "");
      if (
        feature === "identity/password-recovery.tsx" ||
        feature === "identity/login-verification-dialog.tsx"
      ) {
        if (control.endsWith("/shared/editor-dialog"))
          return localPath("./src/ui/editor.tsx");
        if (control.endsWith("/shared/choice-select"))
          return localPath("./src/ui/segmented-choice.tsx");
      }
      if (
        feature === "application-runtime/protocol/admin-components.tsx" &&
        control.endsWith("/features/approval/apply")
      )
        return localPath("./src/approval/apply.tsx");
      if (!feature.startsWith("approval/")) return;
      const file = feature.slice("approval/".length);
      if (
        ["application-fields.tsx", "extended-fields.tsx"].includes(file) &&
        control.endsWith("/shared/choice-select")
      )
        return localPath("./src/ui/choice-select.tsx");
      if (file === "application-route.tsx") {
        if (
          control.endsWith("/features/identity/shared") ||
          control === "approver-choices"
        )
          return localPath("./src/approval/people-picker.tsx");
      }
      if (file === "application-fields.tsx" || file === "extended-fields.tsx") {
        if (control === "date-picker")
          return localPath("./src/approval/date-picker.tsx");
        if (control.endsWith("/ui/input")) return fields;
      }
      if (file === "department-picker.tsx" && control.endsWith("/ui/popover"))
        return fields;
      if (
        (file === "approver-choices.tsx" ||
          file === "control-references.tsx") &&
        control.endsWith("/protocol/directory-reference")
      )
        return localPath("./src/approval/directory-reference.tsx");
    },
  };
}
export default defineConfig(({ mode }) => {
  const { API_PROXY_TARGET: target = "http://127.0.0.1:8080" } = loadEnv(
    mode,
    localPath("./"),
    "API_PROXY_TARGET",
  );
  return {
    plugins: [mobileControls(), react(), tailwindcss()],
    publicDir: localPath("../web/public"),
    resolve: {
      alias: { "@": localPath("../web/src") },
      dedupe: [
        "react",
        "react-dom",
        "react-router",
        "@tanstack/react-query",
        "react-i18next",
      ],
    },
    server: {
      host: "127.0.0.1",
      port: 5180,
      strictPort: true,
      proxy: { "/api": { target }, "^/mcp$": { target } },
    },
    test: {
      environment: "jsdom",
      setupFiles: ["../web/src/test/setup.ts"],
      include: ["src/**/*.test.{ts,tsx}"],
      restoreMocks: true,
    },
  };
});
