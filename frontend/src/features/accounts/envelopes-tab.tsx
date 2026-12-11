import { useMutation, useQuery } from "@connectrpc/connect-query";
import {
	ArchiveIcon,
	ArrowDownIcon,
	ArrowUpIcon,
	GaugeIcon,
	MoreVerticalIcon,
	PencilIcon,
	PlusIcon,
	Trash2Icon,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Amount } from "@/components/amount";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { FormError } from "@/components/form-error";
import { LimitBar } from "@/components/limit-bar";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EnvelopeFormDialog } from "@/features/accounts/envelope-form-dialog";
import { LimitsDialog } from "@/features/accounts/limits-dialog";
import type { Account } from "@/gen/piggybank/v1/account_pb";
import type { Envelope } from "@/gen/piggybank/v1/common_pb";
import { EnvelopeService } from "@/gen/piggybank/v1/envelope_pb";
import { LimitService } from "@/gen/piggybank/v1/limit_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import { errorMessage } from "@/lib/errors";
import { periodLabel } from "@/lib/limits";
import { dotClass } from "@/lib/palette";
import { cn } from "@/lib/utils";

type Dialog =
	| { kind: "create" }
	| { kind: "edit"; envelope: Envelope }
	| { kind: "limits"; envelope: Envelope }
	| { kind: "archive"; envelope: Envelope }
	| { kind: "delete"; envelope: Envelope };

export function EnvelopesTab({ account }: { account: Account }) {
	const { minorUnits } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const usage = useQuery(LimitService.method.listLimitUsage, {
		accountId: account.id,
	});
	const reorder = useMutation(EnvelopeService.method.reorderEnvelopes);
	const archive = useMutation(EnvelopeService.method.archiveEnvelope);
	const remove = useMutation(EnvelopeService.method.deleteEnvelope);
	const [dialog, setDialog] = useState<Dialog | null>(null);
	const [error, setError] = useState<string | null>(null);

	const active = account.envelopes.filter((e) => !e.archived);
	const archived = account.envelopes.filter((e) => e.archived);
	const currency = account.currencyCode;

	async function run(fn: () => Promise<unknown>, ok: string, fallback: string) {
		setError(null);
		try {
			await fn();
		} catch (err) {
			setError(errorMessage(err, fallback));
			return;
		}
		await invalidate();
		toast.success(ok);
	}

	function move(index: number, delta: -1 | 1) {
		const ids = active.map((e) => e.id);
		const target = index + delta;
		const a = ids[index];
		const b = ids[target];
		if (a === undefined || b === undefined) return;
		ids[index] = b;
		ids[target] = a;
		void run(
			() => reorder.mutateAsync({ accountId: account.id, envelopeIds: ids }),
			"Order saved",
			"Could not reorder.",
		);
	}

	return (
		<div className="space-y-3">
			<FormError message={error} />
			<ul className="space-y-2">
				{active.map((env, i) => {
					const limits = (usage.data?.usages ?? []).filter(
						(u) => u.envelopeId === env.id,
					);
					return (
						<li key={env.id}>
							<Card size="sm" data-testid="envelope-card">
								<CardContent className="space-y-3">
									<div className="flex items-center justify-between gap-2">
										<div className="flex min-w-0 items-center gap-2">
											<span
												aria-hidden
												className={cn(
													"size-3 shrink-0 rounded-full",
													dotClass(env.color),
												)}
											/>
											<span className="truncate font-medium">{env.name}</span>
										</div>
										<Amount
											amount={env.balance?.amountMinor ?? 0n}
											currencyCode={currency}
											className="shrink-0 font-semibold"
										/>
									</div>
									{limits.map((u) => (
										<LimitBar
											key={u.limitId}
											spent={u.spent?.amountMinor ?? 0n}
											limit={u.limit?.amountMinor ?? 0n}
											currencyCode={currency}
											minorUnits={minorUnits(currency)}
											periodLabel={periodLabel(u.period, u.rollingDays)}
										/>
									))}
									<div className="flex items-center gap-1">
										<Button
											variant="ghost"
											size="icon-sm"
											aria-label={`Move ${env.name} up`}
											disabled={i === 0}
											onClick={() => move(i, -1)}
										>
											<ArrowUpIcon />
										</Button>
										<Button
											variant="ghost"
											size="icon-sm"
											aria-label={`Move ${env.name} down`}
											disabled={i === active.length - 1}
											onClick={() => move(i, 1)}
										>
											<ArrowDownIcon />
										</Button>
										<Button
											variant="outline"
											size="sm"
											onClick={() =>
												setDialog({ kind: "limits", envelope: env })
											}
										>
											<GaugeIcon /> Limits
										</Button>
										<DropdownMenu>
											<DropdownMenuTrigger asChild>
												<Button
													variant="ghost"
													size="icon-sm"
													className="ml-auto"
													aria-label={`Actions for ${env.name}`}
												>
													<MoreVerticalIcon />
												</Button>
											</DropdownMenuTrigger>
											<DropdownMenuContent align="end">
												<DropdownMenuItem
													onSelect={() =>
														setDialog({ kind: "edit", envelope: env })
													}
												>
													<PencilIcon /> Rename / color
												</DropdownMenuItem>
												<DropdownMenuItem
													onSelect={() =>
														setDialog({ kind: "archive", envelope: env })
													}
												>
													<ArchiveIcon /> Archive
												</DropdownMenuItem>
												<DropdownMenuItem
													variant="destructive"
													onSelect={() =>
														setDialog({ kind: "delete", envelope: env })
													}
												>
													<Trash2Icon /> Delete
												</DropdownMenuItem>
											</DropdownMenuContent>
										</DropdownMenu>
									</div>
								</CardContent>
							</Card>
						</li>
					);
				})}
			</ul>
			<Button variant="outline" onClick={() => setDialog({ kind: "create" })}>
				<PlusIcon /> Add envelope
			</Button>
			{archived.length > 0 ? (
				<div className="space-y-1 pt-2">
					<h3 className="text-sm font-medium text-muted-foreground">
						Archived
					</h3>
					<ul className="text-sm text-muted-foreground">
						{archived.map((env) => (
							<li key={env.id} className="flex justify-between py-1">
								<span>{env.name}</span>
								<Amount
									amount={env.balance?.amountMinor ?? 0n}
									currencyCode={currency}
								/>
							</li>
						))}
					</ul>
				</div>
			) : null}
			{dialog?.kind === "create" ? (
				<EnvelopeFormDialog
					open
					onOpenChange={() => setDialog(null)}
					accountId={account.id}
				/>
			) : null}
			{dialog?.kind === "edit" ? (
				<EnvelopeFormDialog
					open
					onOpenChange={() => setDialog(null)}
					accountId={account.id}
					envelope={dialog.envelope}
				/>
			) : null}
			{dialog?.kind === "archive" ? (
				<ConfirmDialog
					open
					onOpenChange={() => setDialog(null)}
					title={`Archive ${dialog.envelope.name}?`}
					description="The balance must be zero. Archived envelopes leave split presets."
					confirmLabel="Archive"
					onConfirm={() => {
						const id = dialog.envelope.id;
						void run(
							() => archive.mutateAsync({ envelopeId: id }),
							"Envelope archived",
							"Could not archive the envelope.",
						);
					}}
				/>
			) : null}
			{dialog?.kind === "delete" ? (
				<ConfirmDialog
					open
					onOpenChange={() => setDialog(null)}
					title={`Delete ${dialog.envelope.name}?`}
					description="Only envelopes without entries can be deleted. Otherwise archive it."
					confirmLabel="Delete"
					onConfirm={() => {
						const id = dialog.envelope.id;
						void run(
							() => remove.mutateAsync({ envelopeId: id }),
							"Envelope deleted",
							"Could not delete the envelope.",
						);
					}}
				/>
			) : null}
			{dialog?.kind === "limits" ? (
				<LimitsDialog
					open
					onOpenChange={() => setDialog(null)}
					envelope={dialog.envelope}
					accountId={account.id}
					currencyCode={currency}
				/>
			) : null}
		</div>
	);
}
