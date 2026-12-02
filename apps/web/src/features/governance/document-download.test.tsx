import { render, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { expect, it, vi } from "vitest";
import { DocumentDownloadPage } from "./document-download";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  download: vi.fn(),
}));

vi.mock("@/lib/capabilities", () => ({ runtimeRead: api.read }));
vi.mock("./shared", () => ({ downloadContent: api.download }));

it("downloads the authorized workbook when the link is opened", async () => {
  const mime =
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
  api.read.mockResolvedValue({
    filename: "月报.xlsx",
    content: "UEs=",
    mime,
  });
  render(
    <MemoryRouter initialEntries={["/documents/download/42"]}>
      <Routes>
        <Route
          path="/documents/download/:id"
          element={<DocumentDownloadPage />}
        />
      </Routes>
    </MemoryRouter>,
  );
  await waitFor(() =>
    expect(api.download).toHaveBeenCalledWith(
      "月报.xlsx",
      new Uint8Array([80, 75]),
      mime,
    ),
  );
  expect(api.read).toHaveBeenCalledWith(
    "document.artifact.download",
    { id: 42 },
    expect.any(AbortSignal),
  );
});
