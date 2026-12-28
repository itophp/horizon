import { render, waitFor } from "@testing-library/react";
import { expect, it, onTestFinished, vi } from "vitest";
import { ComponentRegistry } from "./component-registry";
import { observeLayoutPresence } from "./layout-presence";
import { collectDataSpecs } from "./data-resolver";
import { BindingIndex, ProtocolRenderer } from "./layout-renderer";
import type { LayoutProps, ProtocolNode } from "./types";

function stack(
  id: string,
  props: LayoutProps,
  ...children: ProtocolNode[]
): ProtocolNode {
  return { type: "layout", layout: { id, kind: "stack", props, children } };
}

const registry = new ComponentRegistry()
  .register("optional", "1.0", ({ props }) => {
    if (props.output === "text") return "Optional action";
    if (props.output === "hidden")
      return <button hidden>Optional action</button>;
    return null;
  })
  .register("carousel", "1.0", ({ children }) => <section>{children}</section>);

function renderNode(node: ProtocolNode, strict = true) {
  return (
    <div ref={strict ? observeLayoutPresence : undefined}>
      <ProtocolRenderer
        node={node}
        dataMap={{}}
        dataIndex={{}}
        registry={registry}
        onEvent={vi.fn()}
      />
    </div>
  );
}

it.each([
  [390, "column", "nowrap", "center", "start", "8px"],
  [768, "row", "wrap", "space-between", "end", "12px 16px"],
  [1440, "row", "wrap", "end", "end", "24px"],
])(
  "merges the matching stack breakpoint at %i",
  (width, direction, wrap, justify, align, gap) => {
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: Number(width) >= Number(query.match(/\d+/)?.[0]),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    onTestFinished(() => {
      vi.unstubAllGlobals();
    });
    const { container } = render(
      renderNode(
        stack("toolbar", {
          direction: "row",
          wrap: "wrap",
          justifyContent: "space-between",
          align: "end",
          gap: "12px 16px",
          responsive: {
            sm: {
              direction: "column",
              wrap: "nowrap",
              justifyContent: "center",
              align: "start",
              gap: "8px",
            },
            xl: { justifyContent: "end", gap: "24px" },
          },
        }),
      ),
    );
    expect(container.querySelector('[data-layout-id="toolbar"]')).toHaveStyle({
      flexDirection: direction,
      flexWrap: wrap,
      justifyContent: justify,
      alignItems: align,
      gap,
    });
  },
);

it("collapses nested optional layouts, preserves bare text and detaches on a legacy page", async () => {
  function tree(output: string) {
    return stack(
      "outer",
      {},
      stack(
        "inner",
        {},
        {
          type: "component",
          component: {
            id: "action",
            kind: "optional",
            version: "1.0",
            props: { output },
          },
        },
      ),
    );
  }
  const { container, rerender } = render(renderNode(tree("none")));
  const outer = container.querySelector('[data-layout-id="outer"]');
  const inner = container.querySelector('[data-layout-id="inner"]');
  expect(inner?.parentElement).toBe(outer);
  expect(outer).toHaveAttribute("data-layout-empty");
  rerender(renderNode(tree("text")));
  await waitFor(() => expect(outer).not.toHaveAttribute("data-layout-empty"));
  expect(inner?.firstChild?.nodeType).toBe(Node.TEXT_NODE);
  rerender(renderNode(tree("hidden")));
  await waitFor(() => expect(outer).toHaveAttribute("data-layout-empty"));
  const button = inner!.querySelector("button")!;
  button.hidden = false;
  await waitFor(() => expect(outer).not.toHaveAttribute("data-layout-empty"));
  button.hidden = true;
  await waitFor(() => expect(outer).toHaveAttribute("data-layout-empty"));
  rerender(renderNode(tree("none"), false));
  await waitFor(() => expect(inner).not.toHaveAttribute("data-layout-empty"));
  expect(outer).not.toHaveAttribute("data-layout-empty");
});

it("keeps content direct for registered primitives under a strict layout", () => {
  const child: ProtocolNode = {
    type: "component",
    component: {
      id: "item",
      kind: "optional",
      version: "1.0",
      props: { output: "text" },
    },
  };
  const { container } = render(
    renderNode(
      stack(
        "root",
        {},
        {
          type: "component",
          component: {
            id: "slides",
            kind: "carousel",
            version: "1.0",
            props: {},
            content: stack("items", {}, stack("item-wrapper", {}, child))
              .layout,
          },
        },
      ),
    ),
  );
  const section = container.querySelector("section");
  expect(section?.firstChild?.nodeType).toBe(Node.TEXT_NODE);
  expect(section).toHaveTextContent("Optional action");
  expect(section?.parentElement).toBe(
    container.querySelector('[data-layout-id="root"]'),
  );
});

it("keeps a table mounted while its reference data loads in the correct layout scope", () => {
  const root = stack(
    "root",
    {},
    stack(
      "child",
      {},
      {
        type: "component",
        component: {
          id: "tasks",
          kind: "table-panel",
          version: "1.0",
          data: "$tasks",
          props: { references: { people: "members.items" } },
        },
      },
    ),
  );
  root.layout!.data = [
    { id: "members", provider: "outer" },
    { id: "tasks", provider: "tasks" },
  ];
  root.layout!.children![0].layout!.data = [
    { id: "members", provider: "inner" },
  ];
  const sources = collectDataSpecs(root);
  expect(
    sources.filter((item) => item.list).map((item) => item.spec.provider),
  ).toEqual(["tasks", "inner"]);
  const inner = sources.find((item) => item.spec.provider === "inner")!;
  const testRegistry = new ComponentRegistry().register(
    "table-panel",
    "1.0",
    ({ dataRefreshing }) => (
      <section aria-label="tasks" aria-busy={dataRefreshing} />
    ),
  );
  const tree = (pending: boolean) => (
    <BindingIndex.Provider
      value={{ [inner.key]: { pending, refetch: vi.fn(), error: null } }}
    >
      <ProtocolRenderer
        node={root}
        registry={testRegistry}
        dataMap={{}}
        dataIndex={{}}
        onEvent={vi.fn()}
      />
    </BindingIndex.Provider>
  );
  const view = render(tree(false));
  const panel = view.getByRole("region");
  view.rerender(tree(true));
  expect(panel).toHaveAttribute("aria-busy", "true");
  view.rerender(tree(false));
  expect(panel).toHaveAttribute("aria-busy", "false");
});
