import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
	createConnectQueryKey,
	useMutation,
	useQuery,
} from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { format } from "date-fns";
import { useState } from "react";
import { toast } from "sonner";
import { SessionsList } from "@/components/sessions-list";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { AdminService } from "@/gen/piggybank/v1/admin_pb";
import { UserRole } from "@/gen/piggybank/v1/common_pb";
import { errorMessage } from "@/lib/errors";

function UsersCard() {
	const users = useQuery(AdminService.method.listUsers, {});
	return (
		<Card>
			<CardHeader>
				<CardTitle>Users</CardTitle>
			</CardHeader>
			<CardContent>
				{users.isPending ? (
					<p className="text-sm text-muted-foreground">Loading...</p>
				) : users.error ? (
					<p className="text-sm text-destructive">Could not load users.</p>
				) : (
					<ul className="divide-y rounded-lg border">
						{users.data?.users.map((u) => (
							<li
								key={u.id}
								className="flex flex-wrap items-center gap-x-3 gap-y-1 p-3"
							>
								<span className="font-medium">{u.username}</span>
								{u.role === UserRole.ADMIN ? <Badge>Admin</Badge> : null}
								{u.hasPassword ? null : (
									<Badge variant="secondary">OAuth only</Badge>
								)}
								<span className="text-sm text-muted-foreground">
									{u.timezone}
								</span>
								{u.createdAt ? (
									<span className="text-sm text-muted-foreground">
										Created {format(timestampDate(u.createdAt), "d MMM yyyy")}
									</span>
								) : null}
							</li>
						))}
					</ul>
				)}
			</CardContent>
		</Card>
	);
}

function SessionsCard() {
	const queryClient = useQueryClient();
	const sessions = useQuery(AdminService.method.listSessions, {});
	const revoke = useMutation(AdminService.method.revokeSession);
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
				schema: AdminService.method.listSessions,
				cardinality: undefined,
			}),
		});
	}

	return (
		<Card>
			<CardHeader>
				<CardTitle>All sessions</CardTitle>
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
						showUser
						sessions={sessions.data?.sessions ?? []}
						onRevoke={(id) => void onRevoke(id)}
					/>
				)}
			</CardContent>
		</Card>
	);
}

export function AdminPage() {
	return (
		<div className="space-y-6">
			<h1 className="text-2xl font-semibold">Admin</h1>
			<UsersCard />
			<SessionsCard />
		</div>
	);
}
