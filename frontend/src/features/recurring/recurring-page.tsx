import { useMutation, useQuery } from "@connectrpc/connect-query";
import {
	PauseIcon,
	PencilIcon,
	PlayIcon,
	PlusIcon,
	SkipForwardIcon,
	Trash2Icon,
} from "lucide-react";
import { Link } from "react-router";
import { toast } from "sonner";
import { Amount } from "@/components/amount";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
	type RecurringExpense,
	RecurringExpenseService,
} from "@/gen/piggybank/v1/recurring_expense_pb";
import { useInvalidateFinance } from "@/hooks/use-finance";
import { formatDateOnlyDisplay } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import { freqFromEnum, intervalSummary, sumByCurrency } from "@/lib/recurrence";

/** "Every 2 weeks from 1 Jan 2026" (plus the end date, when there is one). */
export function scheduleSummary(rule: RecurringExpense): string {
	const freq = freqFromEnum(rule.freq);
	const every = freq ? intervalSummary(freq, rule.interval) : "Custom schedule";
	const end = rule.endOn ? ` until ${formatDateOnlyDisplay(rule.endOn)}` : "";
	return `${every} from ${formatDateOnlyDisplay(rule.startOn)}${end}`;
}

function RuleRow({ rule }: { rule: RecurringExpense }) {
	const invalidate = useInvalidateFinance();
	const setPaused = useMutation(RecurringExpenseService.method.setPaused);
	const skip = useMutation(RecurringExpenseService.method.skipNext);
	const remove = useMutation(
		RecurringExpenseService.method.deleteRecurringExpense,
	);
	const finished = rule.nextRunOn === "";
	const totals = sumByCurrency(rule.lines);

	async function run(
		action: () => Promise<unknown>,
		success: string,
		fallback: string,
	) {
		try {
			await action();
		} catch (err) {
			toast.error(errorMessage(err, fallback));
			return;
		}
		await invalidate();
		toast.success(success);
	}

	return (
		<Card size="sm" data-testid="recurring-row">
			<CardContent className="space-y-3">
				<div className="flex items-start justify-between gap-3">
					<div className="min-w-0 space-y-1">
						<Link
							to={`/recurring/${rule.id}`}
							className="block truncate font-medium underline-offset-4 hover:underline"
						>
							{rule.description}
						</Link>
						<div className="text-xs text-muted-foreground">
							{scheduleSummary(rule)}
						</div>
						<div className="text-xs">
							{finished ? (
								<span data-testid="next-run">Finished</span>
							) : (
								<span data-testid="next-run">
									Next: {formatDateOnlyDisplay(rule.nextRunOn)}
								</span>
							)}
						</div>
					</div>
					<div className="shrink-0 text-right text-sm font-medium">
						{totals.map((t) => (
							<div key={t.currencyCode}>
								<Amount amount={t.amountMinor} currencyCode={t.currencyCode} />
							</div>
						))}
					</div>
				</div>
				{rule.paused || rule.lastError ? (
					<div className="flex flex-wrap items-center gap-1.5">
						{rule.paused ? <Badge variant="secondary">Paused</Badge> : null}
						{rule.lastError ? (
							<Badge variant="destructive" title={rule.lastError}>
								Last run failed
							</Badge>
						) : null}
					</div>
				) : null}
				{rule.lastError ? (
					<p role="alert" className="text-sm text-destructive">
						{rule.lastError}
					</p>
				) : null}
				<div className="flex flex-wrap gap-2">
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={setPaused.isPending}
						onClick={() =>
							void run(
								() =>
									setPaused.mutateAsync({
										recurringExpenseId: rule.id,
										paused: !rule.paused,
									}),
								rule.paused ? "Rule resumed" : "Rule paused",
								"Could not change the rule.",
							)
						}
					>
						{rule.paused ? <PlayIcon /> : <PauseIcon />}
						{rule.paused ? "Resume" : "Pause"}
					</Button>
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={finished || skip.isPending}
						onClick={() =>
							void run(
								() => skip.mutateAsync({ recurringExpenseId: rule.id }),
								"Next occurrence skipped",
								"Could not skip the occurrence.",
							)
						}
					>
						<SkipForwardIcon /> Skip next
					</Button>
					<Button asChild variant="outline" size="sm">
						<Link to={`/recurring/${rule.id}`}>
							<PencilIcon /> Edit
						</Link>
					</Button>
					<ConfirmDialog
						trigger={
							<Button type="button" variant="destructive" size="sm">
								<Trash2Icon /> Delete
							</Button>
						}
						title="Delete this recurring rule?"
						description="Expenses that the rule already created stay. No new ones are created."
						confirmLabel="Delete"
						onConfirm={() =>
							void run(
								() => remove.mutateAsync({ recurringExpenseId: rule.id }),
								"Rule deleted",
								"Could not delete the rule.",
							)
						}
					/>
				</div>
			</CardContent>
		</Card>
	);
}

/** Route /recurring. */
export function RecurringPage() {
	const query = useQuery(
		RecurringExpenseService.method.listRecurringExpenses,
		{},
	);
	const rules = query.data?.recurringExpenses ?? [];
	return (
		<section className="space-y-4">
			<div className="flex items-center justify-between gap-2">
				<h1 className="text-2xl font-semibold">Recurring</h1>
				<Button asChild size="lg">
					<Link to="/recurring/new">
						<PlusIcon /> New rule
					</Link>
				</Button>
			</div>
			{query.isPending ? <Skeleton className="h-32 w-full" /> : null}
			{query.error ? (
				<p role="alert" className="text-sm text-destructive">
					{errorMessage(query.error, "Could not load recurring rules.")}
				</p>
			) : null}
			{!query.isPending && !query.error && rules.length === 0 ? (
				<p className="text-muted-foreground">
					No recurring expenses yet. Add a rule for rent, subscriptions and
					other expenses that repeat.
				</p>
			) : null}
			<ul className="space-y-2">
				{rules.map((rule) => (
					<li key={rule.id}>
						<RuleRow rule={rule} />
					</li>
				))}
			</ul>
		</section>
	);
}
