import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { changeLanguage, i18n } from "@/i18n";
import { MessageAttachment } from "./message-attachment";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

async function openFile(file: File) {
  await changeLanguage("en", false);
  const createObjectURL = vi.fn(() => "blob:https://example.test/preview");
  const revokeObjectURL = vi.fn();
  vi.stubGlobal(
    "URL",
    Object.assign(class extends URL {}, { createObjectURL, revokeObjectURL }),
  );
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <MessageAttachment file={file} />
    </I18nextProvider>,
  );
  const trigger = screen.getByRole("button", {
    name: `View attachment ${file.name}`,
  });
  await user.click(trigger);
  const dialog = within(await screen.findByRole("dialog", { name: file.name }));
  return { dialog, user, trigger, createObjectURL, revokeObjectURL };
}

it("opens an expanded image in the dialog and releases its preview on close", async () => {
  const file = new File(["image data"], "chart.png", { type: "image/png" });
  const { dialog, user, trigger, revokeObjectURL } = await openFile(file);
  expect(dialog.getByRole("img", { name: file.name })).toHaveAttribute(
    "src",
    "blob:https://example.test/preview",
  );
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
  expect(revokeObjectURL).toHaveBeenCalledWith(
    "blob:https://example.test/preview",
  );
});

it("offers a PDF to the browser viewer with a PDF MIME type", async () => {
  const file = new File(["%PDF-1.4"], "report.pdf");
  const { dialog, createObjectURL } = await openFile(file);
  const link = dialog.getByRole("link", { name: "Open PDF in a new tab" });
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  expect(createObjectURL).toHaveBeenCalledWith(
    expect.objectContaining({ type: "application/pdf" }),
  );
});

it.each(["notes.docx", "data.xlsx"])(
  "offers %s for opening in a local app",
  async (name) => {
    const { dialog } = await openFile(new File(["document"], name));
    expect(dialog.getByRole("link", { name: "Download file" })).toHaveAttribute(
      "download",
      name,
    );
  },
);
