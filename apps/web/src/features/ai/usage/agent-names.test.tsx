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
  vi.mocked(aiStatus).mockResolvedValue({
    status: 200,
    headers: new Headers(),
    data: {
      agents: [
        { ref: `${agentId}@2`, version: 2, name: agentName },
        { ref: `${billingAgentId}@1`, version: 1, name: billingAgentName },
        { ref: `${unnamedId}@1`, version: 1, name: unnamedId },
      ],
      averageDurationMs: 0,
      capabilityCount: 0,
      completionRate: 0,
      completionTokens: 0,
      configured: true,
      enabled: true,
      model: "test-model",
      promptTokens: 0,
      registryVersion: "test",
      tasksCompleted: 0,
      tasksFailed: 0,
      tasksTotal: 0,
    },
  });
  vi.mocked(runtimeRead).mockResolvedValue({
    items: [
      { value: agentId, label: agentId },
      { value: billingAgentId, label: billingAgentId },
      { value: unnamedId, label: unnamedId },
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
  expect(runtimeRead).toHaveBeenCalledTimes(1);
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

it("renders a name for rankings and hides codes when a name or access is unavailable", async () => {
  function RankingLabels() {
    const agentLabel = useUsageAgentLabel();
    return (
      <ul>
        <li>{agentLabel(agentId)}</li>
        <li>{agentLabel(unnamedId)}</li>
      </ul>
    );
  }
  const view = render(<RankingLabels />, { wrapper: wrapper() });
  expect(await screen.findByText(agentName)).toBeVisible();
  expect(screen.getByText("Agent name unavailable")).toBeVisible();
  expect(screen.queryByText(unnamedId)).toBeNull();

  session.permissions = ["ai.usage.options"];
  view.rerender(<RankingLabels />);
  expect(screen.queryByText(agentName)).toBeNull();
  expect(screen.queryByText(agentId)).toBeNull();
  expect(screen.getAllByText("Agent name unavailable")).toHaveLength(2);
  expect(runtimeRead).not.toHaveBeenCalled();
});

it("uses the bounded Agent settings projection for a settings reader without workbench access", async () => {
  session.permissions = ["ai.config.read", "ai.usage.options"];
  vi.mocked(runtimeRead).mockResolvedValue({
    agentOptions: [
      { ref: `${agentId}@1`, version: 1, name: "Old name" },
      { ref: `${agentId}@2`, version: 2, name: agentName },
    ],
  });
  function RankingLabel() {
    return <span>{useUsageAgentLabel()(agentId)}</span>;
  }
  render(<RankingLabel />, { wrapper: wrapper() });
  expect(await screen.findByText(agentName)).toBeVisible();
  expect(aiStatus).not.toHaveBeenCalled();
  expect(runtimeRead).toHaveBeenCalledExactlyOnceWith(
    "ai.config.read",
    { agentSearch: {} },
    expect.any(AbortSignal),
  );
});
