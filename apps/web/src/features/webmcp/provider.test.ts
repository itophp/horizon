import { expect, it, vi } from "vitest";
import { WebMcpConnection } from "./provider";

const initialize = vi.hoisted(() => vi.fn());
vi.mock("@opentiny/next-sdk/core", () => ({
  initializeBuiltinWebMCP: initialize,
}));

it.each(["local", "remote"])(
  "cannot publish %s page tools after a concurrent disconnect",
  async (mode) => {
    const connection = new WebMcpConnection();
    const pending =
      mode === "local"
        ? connection.ensureLocalTools()
        : connection.connect(18793, "a".repeat(64));
    await connection.disconnect();
    await pending;
    expect(initialize).not.toHaveBeenCalled();
    expect(connection.registry.isActive()).toBe(false);
    expect(connection.snapshot()).toBe("disconnected");
  },
);
