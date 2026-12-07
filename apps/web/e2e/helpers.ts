import {
  expect,
  test,
  type APIRequestContext,
  type Locator,
} from "@playwright/test";
import type {
  EffectiveConfiguration,
  LoginResult,
} from "../src/api/generated/models";

// The console and the browser fixtures share one entry point: every write is a
// capability invocation, so a test cannot drift from what the UI actually calls.
export async function invoke<T>(
  request: APIRequestContext,
  headers: Record<string, string>,
  name: string,
  input: Record<string, unknown>,
): Promise<T> {
  const response = await request.post(`/api/capabilities/${name}`, {
    headers,
    data: { input, idempotencyKey: crypto.randomUUID() },
  });
  expect(
    response.ok(),
    `${name} failed: ${response.status()} ${await response.text()}`,
  ).toBeTruthy();
  const result = (await response.json()) as {
    status: string;
    errorCode?: string;
    data: T;
  };
  expect(result.status, `${name}: ${result.errorCode ?? ""}`).toBe("succeeded");
  return result.data;
}

export async function resetPreferences(
  request: APIRequestContext,
  headers: Record<string, string>,
) {
  await invoke(request, headers, "settings.preferences.update", {
    changes: [
      { key: "display.language", operation: "reset", value: "" },
      { key: "display.theme", operation: "reset", value: "" },
    ],
  });
}

export const appearanceTest = test.extend<{
  appearance: { language: string; theme: string };
}>({
  appearance: [{ language: "en", theme: "dark" }, { option: true }],
  page: async ({ page, baseURL, appearance }, runTest) => {
    const origin = new URL("/", baseURL).origin;
    const response = await page.request.post("/api/auth/login", {
      headers: { Origin: origin },
      data: { username: "admin", password: "TestOnly!2026Secure" },
    });
    await expect(response).toBeOK();
    const login: LoginResult = await response.json();
    const headers = { Origin: origin, "X-CSRF-Token": login.profile.csrfToken };
    const current = await invoke<EffectiveConfiguration>(
      page.request,
      headers,
      "settings.effective.read",
      {},
    );
    const changes = [
      {
        key: "display.language",
        operation: "set",
        value: JSON.stringify(appearance.language),
      },
      {
        key: "display.theme",
        operation: "set",
        value: JSON.stringify(appearance.theme),
      },
    ];
    const restore = changes.map(({ key }) => {
      const previous = current.entries.find((entry) => entry.key === key);
      return previous?.overridden
        ? { key, operation: "set", value: previous.value }
        : { key, operation: "reset", value: "" };
    });
    try {
      await invoke(page.request, headers, "settings.preferences.update", {
        changes,
      });
      await runTest(page);
    } finally {
      await invoke(page.request, headers, "settings.preferences.update", {
        changes: restore,
      });
    }
  },
});

export async function chooseOption(select: Locator, name: string) {
  await select.click();
  await select.page().getByRole("option", { name, exact: true }).click();
}
