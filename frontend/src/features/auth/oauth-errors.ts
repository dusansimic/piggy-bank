/** Friendly text for the ?error= codes from the OAuth redirects. */
const MESSAGES: Record<string, string> = {
	not_linked:
		"This account is not linked to a user. Ask an admin for an invite, or log in with your password and link it in Settings.",
	identity_in_use: "This account is already linked to another user.",
	already_linked: "This account is already linked to your user.",
	invalid_state:
		"The login session expired or was not valid. Please try again.",
	oauth_failed: "Login with the provider failed. Please try again.",
	oauth_denied: "Login was cancelled at the provider.",
	provider_unavailable:
		"The login provider is not reachable right now. Try again in a minute, or log in with your password.",
	login_required: "Please log in first.",
};

export function oauthErrorMessage(code: string | null): string | null {
	if (!code) return null;
	return MESSAGES[code] ?? "Something went wrong. Please try again.";
}
