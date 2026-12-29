type Props = {
  label: string;
  value: number;
  initial: number;
  min: number;
  max: number;
  onChange: (value: number) => void;
};

export function HeightDivider({
  label,
  value,
  initial,
  min,
  max,
  onChange,
}: Props) {
  function resize(next: number) {
    onChange(Math.max(min, Math.min(max, Math.round(next))));
  }
  return (
    <div
      className="oa-split"
      role="separator"
      aria-orientation="horizontal"
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={value}
      aria-label={label}
      tabIndex={0}
      onPointerDown={(event) => {
        if (event.button === 0)
          event.currentTarget.setPointerCapture(event.pointerId);
      }}
      onPointerMove={(event) => {
        const divider = event.currentTarget;
        if (!divider.hasPointerCapture(event.pointerId)) return;
        const bounds = divider.parentElement!.getBoundingClientRect();
        resize(
          ((event.clientY - bounds.top - divider.offsetHeight / 2) * 100) /
            bounds.height,
        );
      }}
      onKeyDown={(event) => {
        if (event.key === "ArrowUp" || event.key === "ArrowDown") {
          event.preventDefault();
          resize(value + (event.key === "ArrowUp" ? -3 : 3));
        }
      }}
      onDoubleClick={() => onChange(initial)}
    />
  );
}
