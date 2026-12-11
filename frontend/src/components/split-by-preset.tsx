import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useState } from "react";
import { AccountSelect } from "@/components/account-select";
import { MoneyInput } from "@/components/money-input";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import type { Account } from "@/gen/piggybank/v1/account_pb";
import { DepositService } from "@/gen/piggybank/v1/deposit_pb";
import { SplitPresetService } from "@/gen/piggybank/v1/split_preset_pb";
import { useCurrencies } from "@/hooks/use-finance";
import { errorMessage } from "@/lib/errors";

type SplitByPresetProps = {
	accounts: Account[];
	/** Called with envelope id + amount for each non zero result line. */
	onApply: (lines: { envelopeId: string; amount: bigint }[]) => void;
};

/**
 * Expense helper: enter an amount for one account, pick one of its presets,
 * and fill the rows with the allocation (PreviewAllocation, same engine as
 * deposits).
 */
export function SplitByPreset({ accounts, onApply }: SplitByPresetProps) {
	const { minorUnits } = useCurrencies();
	const [accountId, setAccountId] = useState(accounts[0]?.id ?? "");
	const [presetId, setPresetId] = useState("");
	const [amount, setAmount] = useState<bigint | null>(null);
	const [error, setError] = useState<string | null>(null);
	const presets = useQuery(
		SplitPresetService.method.listSplitPresets,
		{ accountId },
		{ enabled: accountId !== "" },
	);
	const preview = useMutation(DepositService.method.previewAllocation);
	const account = accounts.find((a) => a.id === accountId);
	const list = presets.data?.presets ?? [];
	const preset =
		list.find((p) => p.id === presetId) ??
		list.find((p) => p.isDefault) ??
		list[0];

	async function apply() {
		setError(null);
		if (!preset || amount === null || amount <= 0n) {
			return setError("Enter an amount and pick a preset.");
		}
		try {
			const res = await preview.mutateAsync({
				accountId,
				amountMinor: amount,
				items: preset.items,
			});
			if (res.remainderMinor < 0n) {
				return setError("The fixed amounts of this preset exceed the amount.");
			}
			if (res.unallocatedMinor > 0n) {
				return setError("This preset does not use the whole amount.");
			}
			onApply(
				res.lines
					.filter((l) => l.amountMinor > 0n)
					.map((l) => ({ envelopeId: l.envelopeId, amount: l.amountMinor })),
			);
			setAmount(null);
		} catch (err) {
			setError(errorMessage(err, "Could not split the amount."));
		}
	}

	return (
		<div className="space-y-2 rounded-lg border border-dashed p-3">
			<h3 className="text-sm font-medium">Split an amount by preset</h3>
			<div className="grid gap-2 sm:grid-cols-2">
				<div className="space-y-1.5">
					<Label htmlFor="split-account">Account</Label>
					<AccountSelect
						id="split-account"
						accounts={accounts}
						value={accountId}
						onChange={(id) => {
							setAccountId(id);
							setPresetId("");
						}}
					/>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="split-preset">Preset</Label>
					<NativeSelect
						className="w-full"
						id="split-preset"
						value={preset?.id ?? ""}
						onChange={(e) => setPresetId(e.target.value)}
					>
						{list.length === 0 ? (
							<NativeSelectOption value="">No presets</NativeSelectOption>
						) : null}
						{list.map((p) => (
							<NativeSelectOption key={p.id} value={p.id}>
								{p.name}
							</NativeSelectOption>
						))}
					</NativeSelect>
				</div>
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="split-amount">Amount</Label>
				<MoneyInput
					id="split-amount"
					value={amount}
					onChange={setAmount}
					minorUnits={minorUnits(account?.currencyCode ?? "")}
					currencyCode={account?.currencyCode}
				/>
			</div>
			{error ? (
				<p role="alert" className="text-sm text-destructive">
					{error}
				</p>
			) : null}
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={!preset || preview.isPending}
				onClick={() => void apply()}
			>
				Split into rows
			</Button>
		</div>
	);
}
