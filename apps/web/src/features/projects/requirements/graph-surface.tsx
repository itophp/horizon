import {
  useEffect,
  useEffectEvent,
  useRef,
  useState,
  type KeyboardEvent,
} from "react";
import { useTranslation } from "react-i18next";
import { Graph } from "@antv/x6";
import { Fullscreen, Minus, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { formatNumber } from "@/lib/format";
import {
  arrange,
  populate,
  paint,
  reveal,
  type CanvasScene,
} from "./graph-canvas";
import "./graph.css";

const pan: Record<string, [number, number]> = {
  ArrowLeft: [64, 0],
  ArrowRight: [-64, 0],
  ArrowUp: [0, 64],
  ArrowDown: [0, -64],
};
const limits = { minScale: 0.1, maxScale: 2.5 };

export function GraphSurface({
  model,
  activate,
  full,
}: {
  model: CanvasScene;
  activate: (key: string) => void;
  full: boolean;
}) {
  const { t, i18n } = useTranslation("projects");
  const selected = model.nodes.find((node) => node.selected)?.key;
  const host = useRef<HTMLDivElement>(null);
  const canvas = useRef<Graph | null>(null);
  const [initial] = useState(model);
  const [status, setStatus] = useState<"loading" | "ready" | "error">(
    "loading",
  );
  const [scale, setScale] = useState(1);
  const activateCell = useEffectEvent(activate);

  useEffect(() => {
    const container = host.current;
    if (!container) return;
    let disposed = false;
    const graph = new Graph({
      container,
      autoResize: true,
      interacting: false,
      panning: { enabled: true },
      mousewheel: { enabled: true, modifiers: ["ctrl", "meta"], ...limits },
      background: { color: "transparent" },
      grid: { visible: false },
    });
    canvas.current = graph;
    graph.on("cell:click", ({ cell }) => activateCell(cell.id));
    graph.on("scale", ({ sx }) => setScale(sx));
    void arrange(initial)
      .then((layout) => {
        if (disposed) return;
        populate(graph, layout);
        setStatus("ready");
      })
      .catch(() => {
        if (!disposed) setStatus("error");
      });
    return () => {
      disposed = true;
      graph.dispose();
      canvas.current = null;
    };
  }, [initial]);

  useEffect(() => {
    if (status === "ready" && canvas.current) paint(canvas.current, model, t);
  }, [model, t, status]);
  useEffect(() => {
    if (status === "ready" && selected && canvas.current)
      reveal(canvas.current, selected);
  }, [selected, status, full]);

  function onKey(event: KeyboardEvent) {
    const key = (event.target as Element)
      .closest("[data-flow-cell]")
      ?.getAttribute("data-flow-cell");
    if (key && (event.key === "Enter" || event.key === " ")) {
      event.preventDefault();
      if (!event.repeat) activate(key);
    } else if (Object.hasOwn(pan, event.key)) {
      event.preventDefault();
      canvas.current?.translateBy(...pan[event.key]);
    }
  }
  const ready = status === "ready";
  return (
    <div className="requirement-graph-frame">
      <div
        className="requirement-graph-surface"
        ref={host}
        tabIndex={0}
        role="group"
        aria-label={t("graph.hint")}
        onKeyDown={onKey}
        onFocus={(event) => {
          const key = event.target.getAttribute("data-flow-cell");
          if (key && canvas.current) reveal(canvas.current, key);
        }}
      />
      {!ready && (
        <p
          className="requirement-graph-status"
          role={status === "error" ? "alert" : "status"}
        >
          {status === "error" ? t("graph.error") : t("graph.loading")}
        </p>
      )}
      {ready && (
        <div className="requirement-graph-tools">
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t("graph.zoomOut")}
            title={t("graph.zoomOut")}
            onClick={() => canvas.current?.zoom(-0.15, limits)}
          >
            <Minus />
          </Button>
          <Button
            type="button"
            size="xs"
            variant="ghost"
            title={t("graph.reset")}
            aria-label={t("graph.reset")}
            onClick={() => canvas.current?.zoomTo(1)}
          >
            {t("graph.ratio", {
              percent: formatNumber(Math.round(scale * 100), i18n.language),
            })}
          </Button>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t("graph.zoomIn")}
            title={t("graph.zoomIn")}
            onClick={() => canvas.current?.zoom(0.15, limits)}
          >
            <Plus />
          </Button>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t("graph.fit")}
            title={t("graph.fit")}
            onClick={() =>
              canvas.current?.zoomToFit({ padding: 24, maxScale: 1 })
            }
          >
            <Fullscreen />
          </Button>
        </div>
      )}
    </div>
  );
}
