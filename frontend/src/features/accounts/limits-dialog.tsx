import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useState } from "react";
import { toast } from "sonner";
import { AppDialog } from "@/components/app-dialog";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { FormError } from "@/components/form-error";
import { LimitBar } from "@/components/limit-bar";
import { MoneyInput } from "@/components/money-input";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import type { Envelope } from "@/gen/piggybank/v1/common_pb";
import { LimitPeriod } from "@/gen/piggybank/v1/common_pb";
import { LimitService } from "@/gen/piggybank/v1/limit_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import { errorMessage } from "@/lib/errors";
import { PERIOD_CHOICES, periodLabel } from "@/lib/limits";

type Props = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	envelope: Envelope;
	accountId: string;
	currencyCode: string;
};

export function LimitsDialog({
	open,
	onOpenChange,
	envelope,
	accountId,
	currencyCode,
}: Props) {
	const { minorUnits } = useCurrencies();
	const usage = useQuery(LimitService.method.listLimitUsage, { accountId });
	const setLimit = useMutation(LimitService.method.setLimit);
	const delLimit = useMutation(LimitService.method.deleteLimit);
	const invalidate = useInvalidateFinance();
	const [period, setPeriod] = useState<LimitPeriod>(LimitPeriod.WEEK);
	const [days, setDays] = useState("30");
	const [amount, setAmount] = useState<bigint | null>(null);
	const [error, setError] = useState<string | null>(null);
	const mine = (usage.data?.usages ?? []).filter(
		(u) => u.envelopeId === envelope.id,
	);

	async function add(e: React.FormEvent) {
		e.preventDefault();
		setError(null);
		if (amount === null || amount <= 0n) {
			return setError("Enter a limit above zero.");
		}
		const rolling = period === LimitPeriod.ROLLING_DAYS;
		const n = Number(days);
		if (rolling && (!Number.isInteger(n) || n < 1 || n > 366)) {
			return setError("Days must be a whole number from 1 to 366.");
		}
		try {
			await setLimit.mutateAsync({
				envelopeId: envelope.id,
				period,
				rollingDays: rolling ? n : 0,
				amountMinor: amount,
			});
		} catch (err) {
			return setError(errorMessage(err, "Could not save the limit."));
		}
		await invalidate();
		toast.success("Limit saved");
		setAmount(null);
	}

	async function remove(limitId: string) {
		try {
			await delLimit.mutateAsync({ limitId });
		} catch (err) {
			return setError(errorMessage(err, "Could not delete the limit."));
		}
		await invalidate();
	}

	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title={`Limits: ${envelope.name}`}
			description="A limit is a soft warning. You can still save an expense above it."
		>
			<div className="space-y-4">
				{mine.length === 0 ? (
					<p className="text-sm text-muted-foreground">No limits yet.</p>
				) : null}
				<ul className="space-y-3">
					{mine.map((u) => (
						<li key={u.limitId} className="flex items-end gap-2">
							<LimitBar
								className="flex-1"
								spent={u.spent?.amountMinor ?? 0n}
								limit={u.limit?.amountMinor ?? 0n}
								currencyCode={currencyCode}
								minorUnits={minorUnits(currencyCode)}
								periodLabel={periodLabel(u.period, u.rollingDays)}
							/>
							<ConfirmDialog
								trigger={
									<Button variant="ghost" size="sm">
										Remove
									</Button>
								}
								title="Remove this limit?"
								description="Spending is not changed."
								confirmLabel="Remove"
								onConfirm={() => void remove(u.limitId)}
							/>
						</li>
					))}
				</ul>
				<form
					onSubmit={(e) => void add(e)}
					className="space-y-3 border-t pt-3"
					noValidate
				>
					<div className="space-y-1.5">
						<Label htmlFor="limit-period">Period</Label>
						<NativeSelect
							className="w-full"
							id="limit-period"
							value={String(period)}
							onChange={(e) => setPeriod(Number(e.target.value) as LimitPeriod)}
						>
							{PERIOD_CHOICES.map((p) => (
								<NativeSelectOption key={p.value} value={String(p.value)}>
									{p.label}
								</NativeSelectOption>
							))}
						</NativeSelect>
					</div>
					{period === LimitPeriod.ROLLING_DAYS ? (
						<div className="space-y-1.5">
							<Label htmlFor="limit-days">Days</Label>
							<Input
								id="limit-days"
								inputMode="numeric"
								value={days}
								onChange={(e) => setDays(e.target.value)}
							/>
						</div>
					) : null}
					<div className="space-y-1.5">
						<Label htmlFor="limit-amount">Limit</Label>
						<MoneyInput
							id="limit-amount"
							value={amount}
							onChange={setAmount}
							minorUnits={minorUnits(currencyCode)}
							currencyCode={currencyCode}
						/>
					</div>
					<FormError message={error} />
					<Button type="submit" disabled={setLimit.isPending}>
						Add limit
					</Button>
				</form>
			</div>
		</AppDialog>
	);
}
