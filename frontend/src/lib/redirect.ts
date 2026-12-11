/** Accept only same-origin relative paths. Falls back to "/". */
export function safeReturnPath(raw: string | null | undefined): string {
	if (!raw?.startsWith("/") || raw.startsWith("//") || raw.includes("\\")) {
		return "/";
	}
	try {
		const url = new URL(raw, "http://localhost");
		if (url.origin !== "http://localhost") return "/";
	} catch {
		return "/";
	}
	return raw;
}
