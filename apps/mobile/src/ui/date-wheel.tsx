import { useLayoutEffect, useRef, type KeyboardEvent } from "react";

export const rowHeight = 44;

export function DateWheel({
  label,
  min,
  max,
  value,
  onChange,
}: {
  label: string;
  min: number;
  max: number;
  value: number;
  onChange: (value: number) => void;
}) {
  const list = useRef<HTMLDivElement>(null);
  const drag = useRef<{ y: number; top: number } | null>(null);

  // Keep native momentum intact while the highlighted row follows a swipe.
  // Only reposition for taps, keyboard input and calendar corrections.
  useLayoutEffect(() => {
    const el = list.current!;
    if (Math.round(el.scrollTop / rowHeight) !== value - min) {
      el.scrollTop = (value - min) * rowHeight;
    }
  }, [value, min]);

  function select(next: number) {
    const constrained = Math.max(min, Math.min(max, next));
    if (constrained !== value) onChange(constrained);
  }

  function keyDown(event: KeyboardEvent<HTMLDivElement>) {
    const keys: Record<string, number> = {
      ArrowUp: value + 1,
      ArrowDown: value - 1,
      PageUp: value + 10,
      PageDown: value - 10,
      Home: min,
      End: max,
    };
    if (!Object.hasOwn(keys, event.key)) return;
    event.preventDefault();
    select(keys[event.key]);
  }

  // Keep the full four-digit year range without mounting 9,999 rows.
  const start = max > 60 ? Math.max(min, value - 24) : min;
  const end = max > 60 ? Math.min(max, value + 24) : max;
  return (
    <div className="mobile-date-column">
      <span aria-hidden>{label}</span>
      <div
        ref={list}
        className="mobile-date-wheel"
        tabIndex={0}
        role="spinbutton"
        aria-label={label}
        aria-valuemin={min}
        aria-valuemax={max}
        aria-valuenow={value}
        onKeyDown={keyDown}
        onScroll={({ currentTarget }) =>
          select(min + Math.round(currentTarget.scrollTop / rowHeight))
        }
        onClick={({ target }) => {
          if (target instanceof HTMLElement && target.dataset.option) {
            select(Number(target.dataset.option));
          }
        }}
        onPointerDown={(event) => {
          if (event.pointerType === "mouse" && event.button === 0) {
            drag.current = {
              y: event.clientY,
              top: event.currentTarget.scrollTop,
            };
          }
        }}
        onPointerMove={(event) => {
          if (
            !drag.current ||
            event.buttons !== 1 ||
            event.pointerType !== "mouse"
          )
            return;
          const delta = drag.current.y - event.clientY;
          const el = event.currentTarget;
          if (Math.abs(delta) < 4 && !el.hasPointerCapture(event.pointerId))
            return;
          el.setPointerCapture(event.pointerId);
          el.style.scrollSnapType = "none";
          el.scrollTop = drag.current.top + delta;
        }}
        onPointerUp={() => {
          drag.current = null;
        }}
        onLostPointerCapture={({ currentTarget }) => {
          drag.current = null;
          currentTarget.style.scrollSnapType = "";
        }}
      >
        <div aria-hidden style={{ height: (max - min + 1) * rowHeight }}>
          {Array.from({ length: end - start + 1 }, (_, index) => {
            const option = start + index;
            return (
              <span
                key={option}
                data-option={option}
                data-selected={option === value || undefined}
                style={{ top: (option - min) * rowHeight, height: rowHeight }}
              >
                {String(option).padStart(max > 60 ? 4 : 2, "0")}
              </span>
            );
          })}
        </div>
      </div>
    </div>
  );
}
