import { afterEach, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { i18n, changeLanguage } from "@/i18n";
import { SecurityMFA } from "./security-mfa";
import { SecurityPanel } from "./security-panel";

afterEach(() => vi.unstubAllGlobals());

it.each(["enroll", "replace"] as const)(
  "renders the QR code for %s and requires an activation code",
  async (operation) => {
    await changeLanguage("en");
    const replacement = operation === "replace";
    const setupCapability = `identity.mfa.${operation}`;
    const activationCapability = replacement
      ? "identity.mfa.activateReplacement"
      : "identity.mfa.activate";
    const uri =
      "otpauth://totp/Horizon:fixture?secret=PRIVATESETUPKEY&issuer=Horizon";
    let enabled = replacement;
    const inputs: { name: string; input: Record<string, unknown> }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        const name = decodeURIComponent(url.split("/")[3]);
        const payload = JSON.parse(String(init?.body));
        inputs.push({ name, input: payload.input });
        if (name === "identity.mfa.status")
          return Response.json({
            status: "succeeded",
            data: {
              enabled,
              pending: false,
              recoveryRemaining: enabled ? 10 : 0,
            },
          });
        if (name === "identity.mfa.reauthenticate")
          return Response.json({
            status: "succeeded",
            data: { proof: "replacement-proof" },
          });
        if (name === setupCapability)
          return Response.json({
            status: "succeeded",
            data: {
              secret: "PRIVATESETUPKEY",
              uri,
              expiresAt: "2026-11-20T00:00:00Z",
            },
          });
        if (name === activationCapability) {
          enabled = true;
          return Response.json({
            status: "succeeded",
            data: { recoveryCodes: ["single-use-recovery"] },
          });
        }
        throw new Error("unexpected capability");
      }),
    );
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const view = render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <SecurityMFA queryKey={["security-test"]} />
        </QueryClientProvider>
      </I18nextProvider>,
    );
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", {
        name: replacement ? "Replace authenticator" : "Set up authenticator",
      }),
    );
    await user.type(
      screen.getByLabelText("Password", { exact: true }),
      "TestOnly!2026Secure",
    );
    if (replacement) {
      await user.type(
        screen.getByLabelText("Authenticator code or recovery code"),
        "654321",
      );
    }
    await user.click(screen.getByRole("button", { name: "Confirm" }));
    const qr = await screen.findByRole("img", {
      name: "Authenticator setup QR code",
    });
    expect(qr).toBeVisible();
    const { toString } = await import("qrcode");
    const svg = await toString(uri, { type: "svg", margin: 4 });
    expect(qr).toHaveAttribute(
      "src",
      `data:image/svg+xml,${encodeURIComponent(svg)}`,
    );
    expect(screen.queryByText("PRIVATESETUPKEY")).not.toBeInTheDocument();
    expect(inputs.find(({ name }) => name === setupCapability)?.input).toEqual(
      replacement
        ? { proof: "replacement-proof" }
        : { password: "TestOnly!2026Secure" },
    );
    expect(
      JSON.stringify(
        client
          .getQueryCache()
          .getAll()
          .map((query) => query.state.data),
      ),
    ).not.toContain("PRIVATESETUPKEY");
    await user.click(
      screen.getByRole("button", { name: "Activate authenticator" }),
    );
    expect(
      inputs.filter(({ name }) => name === activationCapability),
    ).toHaveLength(0);
    await user.type(
      screen.getByRole("textbox", { name: "Six-digit authenticator code" }),
      "123456",
    );
    await user.click(
      screen.getByRole("button", { name: "Activate authenticator" }),
    );
    expect(await screen.findByText("single-use-recovery")).toBeVisible();
    expect(
      inputs.find(({ name }) => name === activationCapability)?.input,
    ).toEqual({ code: "123456" });
    expect(qr).not.toBeInTheDocument();
    expect(
      JSON.stringify(
        client
          .getQueryCache()
          .getAll()
          .map((query) => query.state.data),
      ),
    ).not.toContain("single-use-recovery");
    await user.click(
      screen.getByRole("button", { name: "I have saved the codes" }),
    );
    expect(screen.queryByText("single-use-recovery")).not.toBeInTheDocument();
    view.unmount();
    client.clear();
  },
);

it("does not access personal security data or run actions in Runtime preview", async () => {
  await changeLanguage("en");
  const mock = vi.fn();
  vi.stubGlobal("fetch", mock);
  render(
    <I18nextProvider i18n={i18n}>
      <SecurityPanel props={{}} readOnly emit={mock} />
    </I18nextProvider>,
  );
  expect(mock).not.toHaveBeenCalled();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
});
