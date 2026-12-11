// The backend starts InvalidArgument messages with a field path, for example
// "lines[2].envelope_id: not found" or "items: fixed amounts exceed total".

export type FieldError = {
	/** "lines", "items", "amount_minor", ... */
	field: string;
	/** Row index from "lines[2]", when there is one. */
	index?: number;
	/** Sub field from "lines[2].envelope_id", when there is one. */
	subField?: string;
	/** The message without the path. */
	text: string;
};

const PATH_RE =
	/^([a-z_][a-z0-9_]*)(?:\[(\d+)\])?(?:\.([a-z_][a-z0-9_]*))?:\s*(.*)$/s;

/** Split "lines[2].envelope_id: text". Returns null when there is no path. */
export function parseFieldError(message: string): FieldError | null {
	const m = PATH_RE.exec(message.trim());
	if (!m) return null;
	const [, field = "", index, subField, text = ""] = m;
	return {
		field,
		index: index === undefined ? undefined : Number(index),
		subField,
		text,
	};
}

export type RowErrors = {
	/** Errors by row index (row of the form, not of the request). */
	rows: Record<number, string>;
	/** Everything that does not point at a row. */
	form: string | null;
};

/**
 * Map a backend message to a row of a list field.
 * @param listField request field that holds the rows ("lines" or "items")
 * @param rowIndexes request index -> form row index. When the form skips
 *   incomplete rows, the indexes differ. Defaults to identity.
 */
export function mapRowError(
	message: string,
	listField: string,
	rowIndexes?: number[],
): RowErrors {
	const parsed = parseFieldError(message);
	if (parsed && parsed.field === listField && parsed.index !== undefined) {
		const row = rowIndexes ? rowIndexes[parsed.index] : parsed.index;
		if (row !== undefined) {
			return { rows: { [row]: parsed.text }, form: null };
		}
	}
	return { rows: {}, form: message };
}
