import { useSearchParams } from "react-router";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { oauthErrorMessage } from "@/features/auth/oauth-errors";
import { IdentitiesCard } from "@/features/settings/identities-card";
import { PasswordCard } from "@/features/settings/password-card";
import { ProfileCard } from "@/features/settings/profile-card";
import { SessionsCard } from "@/features/settings/sessions-card";

export function SettingsPage() {
	const [params] = useSearchParams();
	const urlError = oauthErrorMessage(params.get("error"));
	return (
		<div className="space-y-6">
			<h1 className="text-2xl font-semibold">Settings</h1>
			{urlError ? (
				<Alert variant="destructive">
					<AlertDescription>{urlError}</AlertDescription>
				</Alert>
			) : null}
			<ProfileCard />
			<PasswordCard />
			<IdentitiesCard />
			<SessionsCard />
		</div>
	);
}
