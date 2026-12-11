import {
	createConnectQueryKey,
	useMutation,
	useQuery,
} from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { SessionsList } from "@/components/sessions-list";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { errorMessage } from "@/lib/errors";

export function SessionsCard() {
	const queryClient = useQueryClient();
	const sessions = useQuery(AuthService.method.listMySessions, {});
	const revoke = useMutation(AuthService.method.revokeMySession);
	const [error, setError] = useState<string | null>(null);

	async function onRevoke(sessionId: string) {
		setError(null);
		try {
			await revoke.mutateAsync({ sessionId });
		} catch (err) {
			setError(errorMessage(err, "Could not revoke the session."));
			return;
		}
		toast.success("Session revoked");
		await queryClient.invalidateQueries({
			queryKey: createConnectQueryKey({
				schema: AuthService.method.listMySessions,
				cardinality: undefined,
			}),
		});
	}

	return (
		<Card>
			<CardHeader>
				<CardTitle>My sessions</CardTitle>
			</CardHeader>
			<CardContent className="space-y-3">
				{error ? (
					<Alert variant="destructive" role="alert">
						<AlertDescription>{error}</AlertDescription>
					</Alert>
				) : null}
				{sessions.isPending ? (
					<p className="text-sm text-muted-foreground">Loading...</p>
				) : sessions.error ? (
					<p className="text-sm text-destructive">Could not load sessions.</p>
				) : (
					<SessionsList
						sessions={sessions.data?.sessions ?? []}
						onRevoke={(id) => void onRevoke(id)}
					/>
				)}
			</CardContent>
		</Card>
	);
}
