/** First message of a TanStack Form error list (strings or schema issues). */
export function errorText(errors: readonly unknown[]): string | undefined {
	for (const e of errors) {
		if (typeof e === "string" && e !== "") return e;
		if (e && typeof e === "object" && "message" in e) {
			const m = (e as { message?: unknown }).message;
			if (typeof m === "string" && m !== "") return m;
		}
	}
	return undefined;
}

/** The parts of a TanStack field that the shared inputs need. */
export type FieldLike = {
	state: { value: string; meta: { errors: readonly unknown[] } };
	handleChange: (value: string) => void;
	handleBlur: () => void;
};
