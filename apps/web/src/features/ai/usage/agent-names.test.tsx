import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import { aiStatus } from "@/api/generated/baseline";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeRead } from "@/lib/capabilities";
import { useUsageAgentLabel } from "./agent-names";
import { UsageFilter } from "./filter";

const session = vi.hoisted(() => ({
  tenantId: "workspace",
  account: { id: 1 },
  identityBindingId: "binding",
  permissions: ["assistant:use", "ai.usage.options"],
}));
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
vi.mock("@/api/generated/baseline", () => ({ aiStatus: vi.fn() }));
vi.mock("@/lib/capabilities", () => ({ runtimeRead: vi.fn() }));

const agentId = "agent-df637e3e";
const unnamedId = "agent-1ffbdad0";
const agentName = "Support Agent";
const billingAgentId = "agent-66f86be6";
const billingAgentName = "Billing Agent";
const base = { from: "2026-01-19", to: "2026-01-20", zone: "UTC" };

function wrapper() {
  const client = new QueryClient();
  return function Providers({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>{children}</I18nextProvider>
      </QueryClientProvider>
    );
  };
}

beforeEach(async () => {
  await changeLanguage("en", false);
  vi.clearAllMocks();
  session.permissions = ["assistant:use", "ai.usage.options"];
  vi.mocked(runtimeRead).mockResolvedValue({
    items: [
      { value: agentId, label: agentName, agentNameStatus: "published" },
      {
        value: billingAgentId,
        label: billingAgentName,
        agentNameStatus: "published",
      },
      { value: unnamedId, label: unnamedId },
      { value: "workspace_agent", label: "", agentNameStatus: "builtin" },
    ],
  });
});

it("labels authorized usage options by name and applies the stable Agent ID", async () => {
  const onChange = vi.fn();
  const user = userEvent.setup();
  const Providers = wrapper();
  const filter = (value: string) => (
    <UsageFilter
      field="agent"
      label="Agent"
      base={base}
      value={value}
      onChange={onChange}
    />
  );
  const view = render(filter(""), { wrapper: Providers });
  const search = screen.getByRole("combobox", { name: "Agent" });
  await user.click(search);
  expect(
    await screen.findByRole("option", { name: billingAgentName }),
  ).toBeVisible();
  await user.type(search, "support");
  expect(screen.queryByRole("option", { name: billingAgentName })).toBeNull();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.options",
    expect.objectContaining({ keyword: "support" }),
    expect.any(AbortSignal),
  );
  expect(aiStatus).not.toHaveBeenCalled();
  await user.click(await screen.findByRole("option", { name: agentName }));
  expect(onChange).toHaveBeenCalledWith(agentId);
  view.rerender(filter(agentId));
  expect(await screen.findByDisplayValue(agentName)).toBeVisible();
  expect(screen.queryByText(unnamedId)).toBeNull();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.options",
    expect.objectContaining({ ...base, field: "agent" }),
    expect.any(AbortSignal),
  );
});

it("uses exact version labels and distinguishes restricted, unknown and built-in records without looking up the current catalog", () => {
  function RankingLabels({ restricted = false }: { restricted?: boolean }) {
    const agentLabel = useUsageAgentLabel();
    return (
      <ul>
        <li>
          {agentLabel(
            restricted
              ? { agentNameStatus: "restricted" }
              : { agentNameStatus: "published", agentName: "Previous name" },
          )}
        </li>
        <li>{agentLabel({ agentNameStatus: "unverified" })}</li>
        <li>{agentLabel({ agentNameStatus: "unrecorded" })}</li>
        <li>{agentLabel({ agentNameStatus: "direct" })}</li>
        <li>{agentLabel({ agentNameStatus: "builtin" })}</li>
        <li>{agentLabel({ agentNameStatus: "workflow" })}</li>
        <li>{agentLabel({ agentNameStatus: "error" })}</li>
      </ul>
    );
  }
  const view = render(<RankingLabels />, { wrapper: wrapper() });
  for (const label of [
    "Previous name",
    "Historical name unverified",
    "Agent not recorded",
    "Direct model call",
    "Built-in workspace Agent",
    "Workflow step Agent",
    "Name lookup failed",
  ]) {
    expect(screen.getByText(label)).toBeVisible();
  }
  view.rerender(<RankingLabels restricted />);
  expect(screen.queryByText("Previous name")).toBeNull();
  expect(screen.queryByText(agentId)).toBeNull();
  expect(screen.getByText("Name restricted")).toBeVisible();
  expect(runtimeRead).not.toHaveBeenCalled();
  expect(aiStatus).not.toHaveBeenCalled();
});

it("distinguishes cross-version, multiple Agent and mixed direct calls", () => {
  function MixedRuns() {
    const label = useUsageAgentLabel();
    return (
      <>
        <p>
          {label({
            agentNameStatus: "multiple",
            agentCount: 1,
            versionCount: 2,
          })}
        </p>
        <p>
          {label({
            agentNameStatus: "multiple",
            agentCount: 2,
            versionCount: 2,
            directRequests: 1,
          })}
        </p>
        <p>
          {label({
            agentNameStatus: "published",
            agentName,
            agentCount: 1,
            versionCount: 3,
          })}
        </p>
      </>
    );
  }
  render(<MixedRuns />, { wrapper: wrapper() });
  expect(screen.getByText("One Agent · 2 versions")).toBeVisible();
  expect(screen.getByText("2 Agents · Direct calls · 1")).toBeVisible();
  expect(screen.getByText("Support Agent · 3 versions")).toBeVisible();
});
