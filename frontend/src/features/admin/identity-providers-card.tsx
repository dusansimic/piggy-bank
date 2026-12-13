import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useRef, useState } from "react";
import { toast } from "sonner";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import {
	AdminService,
	type IdentityProvider,
	IdentityProviderKind,
	IdentityProviderSource,
} from "@/gen/piggybank/v1/admin_pb";
import { errorMessage } from "@/lib/errors";
import { useInvalidateAdmin } from "./admin-cache";
import { IdentityProviderDialog } from "./identity-provider-dialog";

function StatusBadge({ p }: { p: IdentityProvider }) {
	if (p.loadError) {
		return (
			<div className="space-y-1">
				<Badge variant="destructive">Error</Badge>
				<p className="max-w-xs text-xs text-muted-foreground">{p.loadError}</p>
			</div>
		);
	}
	return p.enabled ? (
		<Badge variant="secondary">Enabled</Badge>
	) : (
		<Badge variant="outline">Disabled</Badge>
	);
}

export function IdentityProvidersCard() {
	const list = useQuery(AdminService.method.listIdentityProviders, {});
	const update = useMutation(AdminService.method.updateIdentityProvider);
	const remove = useMutation(AdminService.method.deleteIdentityProvider);
	const invalidate = useInvalidateAdmin();

	const [adding, setAdding] = useState(false);
	const [editing, setEditing] = useState<IdentityProvider | null>(null);
	const [disabling, setDisabling] = useState<IdentityProvider | null>(null);
	const [deleting, setDeleting] = useState<IdentityProvider | null>(null);
	const [deleteError, setDeleteError] = useState<string | null>(null);
	const [error, setError] = useState<string | null>(null);
	// Keeps the delete dialog open while the request runs or after it failed.
	const keepDeleteOpen = useRef(false);

	const publicUrl = list.data?.publicUrl ?? "";
	const disabledReason = list.data?.managementDisabledReason ?? "";

	async function setEnabled(p: IdentityProvider, enabled: boolean) {
		setError(null);
		try {
			await update.mutateAsync({
				provider: {
					name: p.name,
					kind: p.kind,
					displayName: p.displayName,
					issuer: p.issuer,
					clientId: p.clientId,
					clientSecret: "",
					scopes: p.scopes,
					trustEmail: p.trustEmail,
					enabled,
				},
			});
		} catch (err) {
			setError(errorMessage(err, "Could not change the provider."));
			return;
		}
		await invalidate();
		toast.success(enabled ? "Provider enabled" : "Provider disabled");
	}

	async function onDelete(p: IdentityProvider) {
		keepDeleteOpen.current = true;
		setDeleteError(null);
		try {
			const res = await remove.mutateAsync({ name: p.name });
			toast.success(
				`Provider deleted. Removed ${res.removedIdentities} logins and invites.`,
			);
		} catch (err) {
			setDeleteError(errorMessage(err, "Could not delete the provider."));
			keepDeleteOpen.current = false;
			return;
		}
		keepDeleteOpen.current = false;
		setDeleting(null);
		await invalidate();
	}

	return (
		<Card>
			<CardHeader className="flex flex-row items-center justify-between gap-2">
				<CardTitle>Identity providers</CardTitle>
				<Button
					size="sm"
					disabled={disabledReason !== ""}
					onClick={() => setAdding(true)}
				>
					Add provider
				</Button>
			</CardHeader>
			<CardContent className="space-y-3">
				{disabledReason ? (
					<Alert>
						<AlertDescription>{disabledReason}</AlertDescription>
					</Alert>
				) : null}
				{error ? (
					<Alert variant="destructive" role="alert">
						<AlertDescription>{error}</AlertDescription>
					</Alert>
				) : null}
				{list.isPending ? (
					<p className="text-sm text-muted-foreground">Loading...</p>
				) : list.error ? (
					<p className="text-sm text-destructive">
						Could not load identity providers.
					</p>
				) : (list.data?.providers.length ?? 0) === 0 ? (
					<p className="text-sm text-muted-foreground">
						No identity providers yet.
					</p>
				) : (
					<Table>
						<TableHeader>
							<TableRow>
								<TableHead>Name</TableHead>
								<TableHead>Kind</TableHead>
								<TableHead>Source</TableHead>
								<TableHead>Status</TableHead>
								<TableHead>Linked</TableHead>
								<TableHead>Invited</TableHead>
								<TableHead>Actions</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{list.data?.providers.map((p) => {
								const fromEnv = p.source === IdentityProviderSource.ENV;
								return (
									<TableRow key={p.name}>
										<TableCell>
											<div className="font-medium">
												{p.displayName || p.name}
											</div>
											<div className="text-xs text-muted-foreground">
												{p.name}
											</div>
										</TableCell>
										<TableCell>
											{p.kind === IdentityProviderKind.GOOGLE
												? "Google"
												: "OIDC"}
										</TableCell>
										<TableCell>{fromEnv ? "Env" : "UI"}</TableCell>
										<TableCell>
											<StatusBadge p={p} />
										</TableCell>
										<TableCell>{p.linkedUsers}</TableCell>
										<TableCell>{p.pendingInvites}</TableCell>
										<TableCell>
											{fromEnv ? (
												<span className="text-sm text-muted-foreground">
													Set in .env
												</span>
											) : (
												<div className="flex flex-wrap gap-2">
													<Button
														variant="outline"
														size="sm"
														aria-label={`Edit ${p.name}`}
														onClick={() => setEditing(p)}
													>
														Edit
													</Button>
													<Button
														variant="outline"
														size="sm"
														aria-label={`${p.enabled ? "Disable" : "Enable"} ${p.name}`}
														onClick={() =>
															p.enabled
																? setDisabling(p)
																: void setEnabled(p, true)
														}
													>
														{p.enabled ? "Disable" : "Enable"}
													</Button>
													<Button
														variant="destructive"
														size="sm"
														aria-label={`Delete ${p.name}`}
														onClick={() => {
															setDeleteError(null);
															setDeleting(p);
														}}
													>
														Delete
													</Button>
												</div>
											)}
										</TableCell>
									</TableRow>
								);
							})}
						</TableBody>
					</Table>
				)}
			</CardContent>

			{adding ? (
				<IdentityProviderDialog
					open
					onOpenChange={setAdding}
					publicUrl={publicUrl}
				/>
			) : null}
			{editing ? (
				<IdentityProviderDialog
					open
					onOpenChange={(o) => {
						if (!o) setEditing(null);
					}}
					provider={editing}
					publicUrl={publicUrl}
				/>
			) : null}
			{disabling ? (
				<ConfirmDialog
					open
					onOpenChange={(o) => {
						if (!o) setDisabling(null);
					}}
					title={`Disable ${disabling.displayName || disabling.name}?`}
					description={`${disabling.linkedUsers} users have a login with this provider. They cannot use it while it is disabled. You can enable it again.`}
					confirmLabel="Disable"
					onConfirm={() => {
						const p = disabling;
						setDisabling(null);
						void setEnabled(p, false);
					}}
				/>
			) : null}
			{deleting ? (
				<ConfirmDialog
					open
					onOpenChange={(o) => {
						if (!o && !keepDeleteOpen.current) setDeleting(null);
					}}
					title={`Delete ${deleting.displayName || deleting.name}?`}
					description={`Removes ${deleting.linkedUsers} linked logins and ${deleting.pendingInvites} invites.`}
					confirmLabel="Delete"
					error={deleteError}
					onConfirm={() => void onDelete(deleting)}
				/>
			) : null}
		</Card>
	);
}
