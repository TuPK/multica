import type { CSSProperties } from "react";
import { cn } from "../../lib/utils";
import { ICON_TILE_RADIUS } from "../../lib/delegora-brand";

export type DelegoraIconMode =
  /** The mark at rest. */
  | "static"
  /** The centre opens and the arms light up in turn: an agent at work, loading, waiting. */
  | "think"
  /**
   * Tile pops in, arms grow out of the centre as the star turns into place.
   * Sign-in only: loading screens use `think`, so the intro never plays twice
   * or gets cut off when loading finishes early.
   */
  | "intro";

interface DelegoraIconProps extends Omit<React.ComponentProps<"svg">, "mode"> {
  mode?: DelegoraIconMode;
  /** `circle` is the avatar form. */
  shape?: "square" | "circle";
  /**
   * Rendered size in px. Sets width/height and picks the optical size (24px and
   * below draws a bigger, heavier star). Omit to size with `className` (1em
   * default); the small optical size is used then.
   */
  size?: number;
  /** Accessible name. Without one the mark is decorative. */
  title?: string;
}

const INTRO_AT_S = 0.15;

/**
 * The Delegora icon: the logo's ring-and-line symbol on a rounded tile. Black
 * tile with white lines in light mode, inverted in dark mode; the centre dot
 * keeps the brand orange.
 */
export function DelegoraIcon({
  mode = "static",
  shape = "square",
  size,
  title,
  className,
  style,
  ...props
}: DelegoraIconProps) {
  const intro = mode === "intro";
  const tileClass = "fill-delegora-ink dark:fill-delegora-paper";
  const lineClass = "stroke-delegora-paper dark:stroke-delegora-ink";
  const delay = (ms: number | string): CSSProperties => ({
    animationDelay: typeof ms === "number" ? `${ms}ms` : ms,
  });
  const symbol = (
    <g transform="translate(5.5 1)">
      <circle cx={32} cy={48} r={20} fill="none" className={lineClass} strokeWidth={9} />
      <line x1={57} y1={10} x2={57} y2={68} className={lineClass} strokeWidth={9} strokeLinecap="round" />
      <circle
        cx={32}
        cy={48}
        r={7}
        fill="#CC6B00"
        className={mode === "think" ? "delegora-arm-fade" : undefined}
      />
    </g>
  );

  return (
    <svg
      viewBox="0 0 100 100"
      role={title ? "img" : undefined}
      aria-label={title}
      aria-hidden={title ? undefined : true}
      className={cn("inline-block shrink-0", size == null && "size-[1em]", intro && "delegora-pop", className)}
      style={{ ...(size != null && { width: size, height: size }), ...(intro && delay("0.1s")), ...style }}
      {...props}
    >
      {shape === "circle" ? (
        <circle cx={50} cy={50} r={50} className={tileClass} />
      ) : (
        <rect width={100} height={100} rx={ICON_TILE_RADIUS} className={tileClass} />
      )}
      <g transform="translate(50 50) scale(0.7) translate(-40 -40)">
        {intro ? <g className="delegora-settle" style={delay(INTRO_AT_S * 1000)}>{symbol}</g> : symbol}
      </g>
    </svg>
  );
}
