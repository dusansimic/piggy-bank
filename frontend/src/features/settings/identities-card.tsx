import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { AuthService } from "@/gen/piggybank/v1/auth_pb";
import { errorMessage } from "@/lib/errors";

export function IdentitiesCard() {
	const queryClient = useQueryClient();
	const identities = useQuery(AuthService.method.listMyIdentities, {});
	const unlink = useMutation(AuthService.method.unlinkIdentity);
	const [error, setError] = useState<string | null>(null);

	async function onUnlink(identityId: string) {
		setError(null);
		try {
			await unlink.mutateAsync({ identityId });
		} catch (err) {
			setError(
				ConnectError.from(err).code === Code.FailedPrecondition
					? "You cannot remove your last login method. Set a password first."
					: errorMessage(err, "Could not unlink the account."),
			);
			return;
		}
		await queryClient.invalidateQueries({
			queryKey: ["connect-query"],
			predicate: (q) =>
				(q.queryKey[1] as { methodName?: string } | undefined)?.methodName ===
				"ListMyIdentities",
		});
	}

	const items = identities.data?.identities ?? [];

	return (
		<Card>
			<CardHeader>
				<CardTitle>Linked accounts</CardTitle>
			</CardHeader>
			<CardContent className="space-y-3">
				{error ? (
					<Alert variant="destructive" role="alert">
						<AlertDescription>{error}</AlertDescription>
					</Alert>
				) : null}
				{identities.isPending ? (
					<p className="text-sm text-muted-foreground">Loading...</p>
				) : items.length === 0 ? (
					<p className="text-sm text-muted-foreground">
						No login providers are enabled on this server.
					</p>
				) : (
					<ul className="divide-y rounded-lg border">
						{items.map((i) => (
							<li
								key={i.provider}
								className="flex items-center justify-between gap-2 p-3"
							>
								<div className="min-w-0">
									<div className="flex items-center gap-2">
										<span className="font-medium">{i.displayName}</span>
										{i.linked ? (
											<Badge variant="secondary">Linked</Badge>
										) : null}
									</div>
									{i.linked && i.email ? (
										<p className="truncate text-sm text-muted-foreground">
											{i.email}
										</p>
									) : null}
								</div>
								{i.linked ? (
									<ConfirmDialog
										trigger={
											<Button
												variant="destructive"
												size="sm"
												aria-label={`Unlink ${i.displayName}`}
											>
												Unlink
											</Button>
										}
										title={`Unlink ${i.displayName}?`}
										description="You will not be able to log in with this account any more."
										confirmLabel="Unlink"
										onConfirm={() => void onUnlink(i.id)}
									/>
								) : (
									<Button asChild variant="outline" size="sm">
										<a
											href={`/auth/${encodeURIComponent(i.provider)}?intent=link&return=${encodeURIComponent("/settings")}`}
										>
											Connect {i.displayName}
										</a>
									</Button>
								)}
							</li>
						))}
					</ul>
				)}
			</CardContent>
		</Card>
	);
}
