import {
	createQueryOptions,
	useQuery,
	useTransport,
} from "@connectrpc/connect-query";
import { useQueries } from "@tanstack/react-query";
import { Link } from "react-router";
import { ActivityRow } from "@/components/activity-row";
import { Amount } from "@/components/amount";
import { LimitBar, limitStatus } from "@/components/limit-bar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { type Account, AccountService } from "@/gen/piggybank/v1/account_pb";
import { LimitService, type LimitUsage } from "@/gen/piggybank/v1/limit_pb";
import { RecurringExpenseService } from "@/gen/piggybank/v1/recurring_expense_pb";
import { useAccounts, useCurrencies } from "@/hooks/use-finance";
import { KIND_LABELS } from "@/lib/accounts";
import { formatDateOnlyDisplay } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import { envelopeIndex } from "@/lib/expense-lines";
import { periodLabel } from "@/lib/limits";
import { dotClass } from "@/lib/palette";
import { cn } from "@/lib/utils";

const RECENT = 10;

const RANK = { over: 0, warning: 1, ok: 2 } as const;

/** Over first, then warning, then ok. Higher share first inside a group. */
export function sortUsages(usages: LimitUsage[]): LimitUsage[] {
	const status = (u: LimitUsage) =>
		limitStatus(u.spent?.amountMinor ?? 0n, u.limit?.amountMinor ?? 0n);
	const share = (u: LimitUsage) => {
		const limit = u.limit?.amountMinor ?? 0n;
		return limit > 0n ? ((u.spent?.amountMinor ?? 0n) * 10000n) / limit : 0n;
	};
	return [...usages].sort((a, b) => {
		const byStatus = RANK[status(a)] - RANK[status(b)];
		if (byStatus !== 0) return byStatus;
		const sa = share(a);
		const sb = share(b);
		return sa === sb ? 0 : sa > sb ? -1 : 1;
	});
}

function AccountCard({
	account,
	usages,
}: {
	account: Account;
	usages: LimitUsage[];
}) {
	const { minorUnits } = useCurrencies();
	const envelopes = account.envelopes.filter((e) => !e.archived);
	return (
		<Card size="sm" data-testid="account-card">
			<CardHeader>
				<CardTitle className="flex items-start justify-between gap-2">
					<Link
						to={`/accounts/${account.id}`}
						className="min-w-0 truncate underline-offset-4 hover:underline"
					>
						{account.name}
					</Link>
					{account.balance ? (
						<Amount
							amount={account.balance.amountMinor}
							currencyCode={account.balance.currencyCode}
							className="shrink-0"
						/>
					) : null}
				</CardTitle>
				<Badge variant="secondary" className="w-fit">
					{KIND_LABELS[account.kind]}
				</Badge>
			</CardHeader>
			<CardContent>
				<ul className="space-y-2">
					{envelopes.map((env) => {
						const limits = usages.filter((u) => u.envelopeId === env.id);
						return (
							<li key={env.id} className="space-y-1">
								<div className="flex items-center justify-between gap-2 text-sm">
									<span className="flex min-w-0 items-center gap-2">
										<span
											aria-hidden
											className={cn(
												"size-2.5 shrink-0 rounded-full",
												dotClass(env.color),
											)}
										/>
										<span className="truncate">{env.name}</span>
									</span>
									<Amount
										amount={env.balance?.amountMinor ?? 0n}
										currencyCode={account.currencyCode}
									/>
								</div>
								{limits.slice(0, 1).map((u) => (
									<LimitBar
										key={u.limitId}
										spent={u.spent?.amountMinor ?? 0n}
										limit={u.limit?.amountMinor ?? 0n}
										currencyCode={account.currencyCode}
										minorUnits={minorUnits(account.currencyCode)}
										periodLabel={periodLabel(u.period, u.rollingDays)}
									/>
								))}
							</li>
						);
					})}
				</ul>
			</CardContent>
		</Card>
	);
}

function RecentActivity({ accounts }: { accounts: Account[] }) {
	const transport = useTransport();
	const results = useQueries({
		queries: accounts.map((a) => ({
			...createQueryOptions(
				AccountService.method.listActivity,
				{ accountId: a.id, pageSize: RECENT },
				{ transport },
			),
		})),
	});
	const index = envelopeIndex(accounts);
	const entries = results
		.flatMap((r) => r.data?.entries ?? [])
		.sort((a, b) =>
			a.occurredOn === b.occurredOn ? 0 : a.occurredOn > b.occurredOn ? -1 : 1,
		)
		.slice(0, RECENT);
	const loading = results.some((r) => r.isPending);
	return (
		<Card size="sm">
			<CardHeader>
				<CardTitle>Recent activity</CardTitle>
			</CardHeader>
			<CardContent>
				{loading && entries.length === 0 ? (
					<Skeleton className="h-16 w-full" />
				) : null}
				{!loading && entries.length === 0 ? (
					<p className="text-sm text-muted-foreground">Nothing yet.</p>
				) : null}
				<ul>
					{entries.map((e) => {
						const info = index.get(e.envelopeId);
						return (
							<ActivityRow
								key={e.id}
								entry={e}
								context={
									info
										? `${info.account.name} / ${info.envelope.name}`
										: undefined
								}
							/>
						);
					})}
				</ul>
			</CardContent>
		</Card>
	);
}

const UPCOMING_DAYS = 14;

function UpcomingRecurring() {
	const query = useQuery(RecurringExpenseService.method.listUpcoming, {
		days: UPCOMING_DAYS,
	});
	const items = query.data?.occurrences ?? [];
	return (
		<Card size="sm" data-testid="upcoming-card">
			<CardHeader>
				<CardTitle className="flex items-center justify-between gap-2">
					<span>Upcoming recurring</span>
					<Link
						to="/recurring"
						className="text-sm font-normal underline-offset-4 hover:underline"
					>
						All recurring
					</Link>
				</CardTitle>
			</CardHeader>
			<CardContent>
				{query.isPending ? <Skeleton className="h-12 w-full" /> : null}
				{query.error ? (
					<p role="alert" className="text-sm text-destructive">
						{errorMessage(query.error, "Could not load upcoming expenses.")}
					</p>
				) : null}
				{!query.isPending && !query.error && items.length === 0 ? (
					<p className="text-sm text-muted-foreground">
						Nothing due in the next {UPCOMING_DAYS} days.
					</p>
				) : null}
				<ul className="divide-y">
					{items.map((o) => (
						<li
							key={`${o.recurringExpenseId}-${o.occursOn}`}
							data-testid="upcoming-row"
							data-date={o.occursOn}
							className="flex items-start justify-between gap-3 py-2 text-sm"
						>
							<div className="min-w-0">
								<Link
									to={`/recurring/${o.recurringExpenseId}`}
									className="block truncate font-medium underline-offset-4 hover:underline"
								>
									{o.description}
								</Link>
								<div className="text-xs text-muted-foreground">
									{formatDateOnlyDisplay(o.occursOn, "EEE d MMM")}
								</div>
							</div>
							<div className="shrink-0 text-right">
								{o.subtotals.map((s) => (
									<div key={s.currencyCode}>
										<Amount
											amount={s.amountMinor}
											currencyCode={s.currencyCode}
										/>
									</div>
								))}
							</div>
						</li>
					))}
				</ul>
			</CardContent>
		</Card>
	);
}

export function DashboardPage() {
	const { data, isPending, error } = useAccounts();
	const usage = useQuery(LimitService.method.listLimitUsage, {});
	const { minorUnits } = useCurrencies();
	const accounts = data?.accounts ?? [];
	const usages = usage.data?.usages ?? [];
	const index = envelopeIndex(accounts);
	const sorted = sortUsages(usages);

	return (
		<section className="space-y-6">
			<h1 className="text-2xl font-semibold">Dashboard</h1>
			{isPending ? <Skeleton className="h-32 w-full" /> : null}
			{error ? (
				<p role="alert" className="text-sm text-destructive">
					{errorMessage(error, "Could not load accounts.")}
				</p>
			) : null}
			{!isPending && !error && accounts.length === 0 ? (
				<Card size="sm">
					<CardContent className="space-y-2">
						<p className="text-muted-foreground">
							Create your first account to start.
						</p>
						<Button asChild>
							<Link to="/accounts">Go to accounts</Link>
						</Button>
					</CardContent>
				</Card>
			) : null}
			<div className="grid gap-3 md:grid-cols-2">
				{accounts.map((a) => (
					<AccountCard key={a.id} account={a} usages={usages} />
				))}
			</div>
			{sorted.length > 0 ? (
				<Card size="sm">
					<CardHeader>
						<CardTitle>Limits</CardTitle>
					</CardHeader>
					<CardContent>
						<ul className="space-y-3">
							{sorted.map((u) => {
								const info = index.get(u.envelopeId);
								const code =
									info?.account.currencyCode ?? u.limit?.currencyCode ?? "";
								return (
									<li key={u.limitId} data-testid="limit-usage">
										<div className="text-sm font-medium">
											{info?.envelope.name ?? "Envelope"}
											{info ? (
												<span className="font-normal text-muted-foreground">
													{" "}
													({info.account.name})
												</span>
											) : null}
										</div>
										<LimitBar
											spent={u.spent?.amountMinor ?? 0n}
											limit={u.limit?.amountMinor ?? 0n}
											currencyCode={code}
											minorUnits={minorUnits(code)}
											periodLabel={periodLabel(u.period, u.rollingDays)}
										/>
									</li>
								);
							})}
						</ul>
					</CardContent>
				</Card>
			) : null}
			{accounts.length > 0 ? <RecentActivity accounts={accounts} /> : null}
			<UpcomingRecurring />
		</section>
	);
}
