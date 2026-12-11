// Envelope colors are palette tokens. The server only checks the token shape.

export const PALETTE = [
	"slate",
	"red",
	"orange",
	"amber",
	"green",
	"teal",
	"blue",
	"violet",
	"pink",
] as const;

export type PaletteColor = (typeof PALETTE)[number];

// Full class names so Tailwind can see them.
export const DOT_CLASS: Record<PaletteColor, string> = {
	slate: "bg-slate-500",
	red: "bg-red-500",
	orange: "bg-orange-500",
	amber: "bg-amber-500",
	green: "bg-green-500",
	teal: "bg-teal-500",
	blue: "bg-blue-500",
	violet: "bg-violet-500",
	pink: "bg-pink-500",
};

export function dotClass(color: string): string {
	return DOT_CLASS[color as PaletteColor] ?? DOT_CLASS.slate;
}
