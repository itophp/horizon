import { createPublicKey, webcrypto } from "node:crypto";
import { afterEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { changeLanguage, i18n } from "@/i18n";
import { downloadContent } from "@/features/governance/shared";
import { iamSubaccountKeyRegister } from "@/lib/capabilities";
import { SubaccountKeyEditor } from "./subaccount-forms";

vi.mock("@/lib/capabilities", () => ({
  iamSubaccountKeyRegister: vi.fn(),
  iamSubaccountSave: vi.fn(),
}));
vi.mock("@/features/governance/shared", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/features/governance/shared")>()),
  downloadContent: vi.fn(),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

it("registers a permanent key and sends only the public key", async () => {
  await changeLanguage("en");
  vi.stubGlobal("crypto", webcrypto);
  const onSaved = vi.fn();
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <SubaccountKeyEditor
        id="test-subaccount"
        onSaved={onSaved}
        onClose={() => undefined}
      />
    </I18nextProvider>,
  );
  await user.type(
    screen.getByLabelText("Integration source"),
    "External service",
  );
  const key = "-----BEGIN PUBLIC KEY-----\nfixture\n-----END PUBLIC KEY-----";
  await user.click(screen.getByRole("textbox", { name: "Ed25519 public key" }));
  await user.paste(key);
  await user.click(screen.getByRole("radio", { name: "Never expires" }));
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(iamSubaccountKeyRegister).toHaveBeenCalledWith(
    {
      id: "test-subaccount",
      source: "External service",
      publicKey: key,
      neverExpires: true,
      expiresAt: undefined,
      password: undefined,
    },
    expect.any(String),
    expect.any(AbortSignal),
  );
});

it("generates a matching key pair locally and registers only the public PEM", async () => {
  await changeLanguage("en");
  vi.stubGlobal("crypto", webcrypto);
  const user = userEvent.setup();
  const onSaved = vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <SubaccountKeyEditor
        id="test-subaccount"
        onSaved={onSaved}
        onClose={() => undefined}
      />
    </I18nextProvider>,
  );

  await user.type(screen.getByLabelText("Integration source"), "ERP");
  await user.click(screen.getByRole("button", { name: "Generate key pair" }));
  await user.click(
    await screen.findByRole("button", { name: "Download private key" }),
  );
  await waitFor(() => expect(downloadContent).toHaveBeenCalledOnce());
  const publicKey = (
    screen.getByRole("textbox", {
      name: "Ed25519 public key",
    }) as HTMLTextAreaElement
  ).value;
  const [name, privateKey] = vi.mocked(downloadContent).mock.calls[0];
  expect(name).toBe("iam-subaccount-private.pem");
  expect(
    typeof privateKey === "string" &&
      createPublicKey(privateKey).export({ type: "spki", format: "pem" }) ===
        publicKey,
  ).toBe(true);
  expect(iamSubaccountKeyRegister).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(iamSubaccountKeyRegister).toHaveBeenCalledExactlyOnceWith(
    {
      id: "test-subaccount",
      source: "ERP",
      publicKey,
      expiresAt: undefined,
      neverExpires: false,
      password: undefined,
    },
    expect.any(String),
    expect.any(AbortSignal),
  );
});
