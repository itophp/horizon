import { useEffect, useId, useRef, useState, type CSSProperties } from "react";

// The tangent is flat at the centre of the lens. Only the rounded rim bends
// the backdrop. Red and green encode signed horizontal/vertical offsets.
export function fillLensMap({ width, height, data }: ImageData) {
  const radius = Math.min(width, height) / 2;
  const bevel = Math.min(15, radius * 0.52);
  for (let y = 0; y < height; y++) {
    const dy = y + 0.5 - Math.max(radius, Math.min(y + 0.5, height - radius));
    for (let x = 0; x < width; x++) {
      const dx = x + 0.5 - Math.max(radius, Math.min(x + 0.5, width - radius));
      const distance = Math.hypot(dx, dy);
      const depth = (radius - distance) / bevel;
      const shift =
        depth > 0 && depth < 1
          ? (126 * Math.sin(Math.PI * Math.sqrt(depth))) / distance
          : 0;
      const index = (y * width + x) * 4;
      data[index] = 128 - dx * shift;
      data[index + 1] = 128 - dy * shift;
      data[index + 3] = 255;
    }
  }
}

// This layer never captures the page. It supplies a small static displacement
// texture to the compositor, which samples the live backdrop as it scrolls.
export function LiquidLens() {
  const lens = useRef<HTMLSpanElement>(null);
  const id = useId();
  const [map, setMap] = useState<{
    width: number;
    height: number;
    href: string;
  }>();
  useEffect(() => {
    const surface = lens.current!;
    const host = surface.parentElement!;
    const motion = window.matchMedia?.("(prefers-reduced-motion: reduce)");
    function reflect(event: PointerEvent) {
      if (motion?.matches) return;
      const rect = host.getBoundingClientRect();
      surface.style.setProperty("--light-x", `${event.clientX - rect.left}px`);
      surface.style.setProperty("--light-y", `${event.clientY - rect.top}px`);
    }
    host.addEventListener("pointermove", reflect);
    host.addEventListener("pointerdown", reflect);

    let observer: ResizeObserver | undefined;
    if (window.CSS?.supports("filter", "url(#lens)") && window.ResizeObserver) {
      const canvas = document.createElement("canvas");
      const context = canvas.getContext("2d");
      if (context) {
        observer = new ResizeObserver(([entry]) => {
          const width = Math.round(entry.contentRect.width);
          const height = Math.round(entry.contentRect.height);
          if (!width || !height) return;
          canvas.width = width;
          canvas.height = height;
          const image = context.createImageData(width, height);
          fillLensMap(image);
          context.putImageData(image, 0, 0);
          setMap({ width, height, href: canvas.toDataURL() });
        });
        observer.observe(surface);
      }
    }
    return () => {
      observer?.disconnect();
      host.removeEventListener("pointermove", reflect);
      host.removeEventListener("pointerdown", reflect);
    };
  }, []);
  return (
    <span
      className="liquid-lens"
      ref={lens}
      aria-hidden
      style={
        map ? ({ "--refraction": `url("#${id}")` } as CSSProperties) : undefined
      }
    >
      <span className="liquid-surface" />
      {map && (
        <svg width="0" height="0" className="absolute size-0" focusable="false">
          <defs>
            <filter
              id={id}
              x="0"
              y="0"
              filterUnits="userSpaceOnUse"
              width={map.width}
              height={map.height}
              colorInterpolationFilters="sRGB"
            >
              <feImage
                href={map.href}
                width={map.width}
                height={map.height}
                preserveAspectRatio="none"
                result="lens"
              />
              <feDisplacementMap
                in="SourceGraphic"
                in2="lens"
                scale="26"
                xChannelSelector="R"
                yChannelSelector="G"
              />
            </filter>
          </defs>
        </svg>
      )}
    </span>
  );
}
