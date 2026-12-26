import { useId } from "react";
import { useTranslation } from "react-i18next";

export function Watermark({ displayName }: { displayName?: string }) {
  const id = useId();
  const { t } = useTranslation("common");
  // Keep long names inside each tile without truncating the account identifier.
  const lines = [
    t("watermark.platform"),
    ...(displayName?.match(/.{1,18}/gu) ?? []),
  ];
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      className="pointer-events-none fixed inset-0 z-[110] size-full text-foreground opacity-[0.08] select-none"
    >
      <defs>
        <pattern
          id={id}
          patternUnits="userSpaceOnUse"
          width={300}
          height={128 + lines.length * 20}
          patternTransform="rotate(-24 150 84)"
        >
          <g
            fill="currentColor"
            fontSize={14}
            fontWeight={500}
            textAnchor="middle"
          >
            {lines.map((line, index) => (
              <text key={index} x={150} y={79 + index * 20}>
                {line}
              </text>
            ))}
          </g>
        </pattern>
      </defs>
      <rect width="100%" height="100%" fill={`url(#${id})`} />
    </svg>
  );
}
