import { act, render, screen, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { BrowserRouter } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { EmployeeSupplementPage } from "./supplement-page";

const token = "ab".repeat(32);
const path = "/onboarding/supplement";
const send = vi.fn<typeof fetch>();
const fields = {
  groups: [
    { key: "personal", fields: ["mobile", "city"] },
    { key: "education", multiple: true, fields: ["school", "degree"] },
  ],
};

function succeeded(data: unknown, replayed = false) {
  return Response.json({ status: "succeeded", data, replayed });
}
function mount(hash = token) {
  window.history.replaceState(null, "", path + "#" + hash);
  render(
    <BrowserRouter>
      <I18nextProvider i18n={i18n}>
        <EmployeeSupplementPage />
      </I18nextProvider>
    </BrowserRouter>,
  );
  return userEvent.setup();
}
function request(index: number) {
  const [url, options] = send.mock.calls[index];
  return {
    url,
    body: JSON.parse(String(options?.body)),
    key: new Headers(options?.headers).get("Idempotency-Key"),
    cache: options?.cache,
  };
}

beforeEach(async () => {
  await changeLanguage("en", false);
  send.mockReset();
  vi.stubGlobal("fetch", send);
});
afterEach(() => {
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

it("removes malformed fragments without contacting the gateway", async () => {
  mount(token.toUpperCase());
  expect(await screen.findByRole("alert")).toHaveTextContent(
    /invalid, expired/,
  );
  expect(window.location.hash).toBe("");
  expect(send).not.toHaveBeenCalled();
});

it("uses the public endpoint even if the browser has a session cookie", async () => {
  send.mockImplementation(async () => succeeded({ groups: [] }));
  document.cookie = "session=example; path=/";
  try {
    window.history.replaceState(null, "", path + "#" + token);
    render(
      <StrictMode>
        <BrowserRouter>
          <I18nextProvider i18n={i18n}>
            <EmployeeSupplementPage />
          </I18nextProvider>
        </BrowserRouter>
      </StrictMode>,
    );
    expect(await screen.findByText(/There are no details/)).toBeInTheDocument();
    expect(window.location.href).not.toContain(token);
    expect(JSON.stringify(window.history.state)).not.toContain(token);
    for (const [url, init] of send.mock.calls) {
      expect(url).toBe(
        "/api/public/capabilities/hr.onboarding.supplementFields",
      );
      expect(JSON.parse(String(init?.body))).toEqual({
        version: "1.0.0",
        input: { token },
      });
    }
  } finally {
    document.cookie = "session=; max-age=0; path=/";
  }
});

it("renders only missing fields and submits a single confidential patch without a session", async () => {
  vi.stubGlobal("crypto", {
    getRandomValues: crypto.getRandomValues.bind(crypto),
  });
  let complete!: (response: Response) => void;
  send
    .mockResolvedValueOnce(
      succeeded({
        ...fields,
        profile: { name: "Private name", mobile: "private" },
      }),
    )
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          complete = resolve;
        }),
    );
  const user = mount();
  const mobile = await screen.findByLabelText("Mobile");
  expect(mobile).toHaveValue("");
  expect(screen.queryByLabelText("Name")).not.toBeInTheDocument();
  expect(screen.queryByText("Private name")).not.toBeInTheDocument();
  expect(window.location.hash).toBe("");
  expect(request(0)).toEqual({
    url: "/api/public/capabilities/hr.onboarding.supplementFields",
    body: { version: "1.0.0", input: { token } },
    key: null,
    cache: "no-store",
  });
  await user.type(mobile, "  ");
  const add = screen.getByRole("button", { name: "Add Education" });
  await user.click(add);
  const submit = screen.getByRole("button", { name: "Submit details" });
  await user.click(submit);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Fill in at least one field.",
  );
  expect(send).toHaveBeenCalledTimes(1);
  await user.type(mobile, "13800000000");
  await user.type(screen.getByLabelText("School"), "Example College");
  await user.click(add);
  await user.dblClick(submit);
  expect(submit).toBeDisabled();
  expect(send).toHaveBeenCalledTimes(2);
  expect(request(1)).toEqual({
    url: "/api/public/capabilities/hr.onboarding.supplement",
    body: {
      version: "1.0.0",
      input: {
        token,
        profile: {
          mobile: "13800000000",
          education: [{ school: "Example College" }],
        },
      },
    },
    key: expect.stringMatching(
      /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
    ),
    cache: "no-store",
  });
  complete(succeeded({ submitted: true }));
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Details submitted",
  );
  expect(screen.queryByLabelText("Mobile")).not.toBeInTheDocument();
});

it("keeps the same key for an uncertain submission, renews it after edits and accepts an empty replay", async () => {
  send
    .mockResolvedValueOnce(succeeded(fields))
    .mockRejectedValueOnce(new TypeError("offline"))
    .mockResolvedValueOnce(
      Response.json({ code: "unavailable" }, { status: 503 }),
    )
    .mockResolvedValueOnce(succeeded(undefined, true));
  const user = mount();
  const city = await screen.findByLabelText("City");
  await user.type(city, "York");
  const submit = screen.getByRole("button", { name: "Submit details" });
  await user.click(submit);
  expect(await screen.findByRole("alert")).toBeInTheDocument();
  expect(city).toHaveValue("York");
  await user.click(submit);
  expect(await screen.findByRole("alert")).toBeInTheDocument();
  expect(request(2).key).toBe(request(1).key);
  await user.type(city, "shire");
  await user.click(submit);
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Details submitted",
  );
  expect(request(3).key).not.toBe(request(2).key);
});

it("handles unavailable links without showing profile data or requesting sign-in", async () => {
  send.mockResolvedValueOnce(
    Response.json({ code: "not_found" }, { status: 404 }),
  );
  mount();
  expect(await screen.findByRole("alert")).toHaveTextContent(
    /invalid, expired/,
  );
  expect(window.location.pathname).toBe(path);
  expect(send).toHaveBeenCalledTimes(1);
});

it.each([null, { key: "next" }])(
  "discards the previous employee's input on a second scan in the same tab with history state %j",
  async (state) => {
    send
      .mockResolvedValueOnce(succeeded(fields))
      .mockResolvedValueOnce(succeeded(fields));
    const user = mount();
    await user.type(await screen.findByLabelText("City"), "Private city");
    const next = "cd".repeat(32);
    act(() => {
      window.history.pushState(state, "", path + "#" + next);
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    await waitFor(() => expect(send).toHaveBeenCalledTimes(2));
    expect(request(1).body.input).toEqual({ token: next });
    expect(window.location.hash).toBe("");
    expect(await screen.findByLabelText("City")).toHaveValue("");
  },
);

it("shows an HR edit conflict and never turns the failed envelope into a receipt", async () => {
  send
    .mockResolvedValueOnce(succeeded(fields))
    .mockResolvedValueOnce(
      Response.json({ status: "failed", errorCode: "conflict" }),
    );
  const user = mount();
  await user.type(await screen.findByLabelText("City"), "York");
  await user.click(screen.getByRole("button", { name: "Submit details" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "HR updated your information.",
  );
  expect(screen.queryByLabelText("City")).not.toBeInTheDocument();
});

it("retries the form load without a URL token and localizes the empty state", async () => {
  send
    .mockRejectedValueOnce(new TypeError("offline"))
    .mockResolvedValueOnce(succeeded({ groups: [] }));
  const user = mount();
  const retry = await screen.findByRole("button", { name: "Reload form" });
  expect(window.location.hash).toBe("");
  await user.click(retry);
  expect(request(1)).toEqual(request(0));
  await user.click(screen.getByRole("button", { name: "中文" }));
  await waitFor(() =>
    expect(screen.getByRole("status")).toHaveTextContent(
      "目前没有需要补充的项目",
    ),
  );
  expect(send).toHaveBeenCalledTimes(2);
});
