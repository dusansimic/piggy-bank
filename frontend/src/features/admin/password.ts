/** Random password of `length` characters from the base64url alphabet. */
export function generatePassword(length = 20): string {
	const bytes = new Uint8Array(length);
	crypto.getRandomValues(bytes);
	let binary = "";
	for (const b of bytes) binary += String.fromCharCode(b);
	return btoa(binary)
		.replace(/\+/g, "-")
		.replace(/\//g, "_")
		.replace(/=+$/, "")
		.slice(0, length);
}
