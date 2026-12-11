import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";
import { toast } from "sonner";
import { AccountSelect } from "@/components/account-select";
import { AppDialog } from "@/components/app-dialog";
import { EnvelopeSelect } from "@/components/envelope-select";
import { FormError } from "@/components/form-error";
import { MoneyInput } from "@/components/money-input";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useAccountScope } from "@/features/accounts/use-account-scope";
import { EnvelopeService } from "@/gen/piggybank/v1/envelope_pb";
import { useCurrencies, useInvalidateFinance } from "@/hooks/use-finance";
import { useMe } from "@/hooks/use-me";
import { todayIn } from "@/lib/dates";
import { errorMessage } from "@/lib/errors";
import { parseFieldError } from "@/lib/field-errors";

type TransferDialogProps = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	accountId?: string;
	fromEnvelopeId?: string;
};

export function TransferDialog({
	open,
	onOpenChange,
	accountId,
	fromEnvelopeId,
}: TransferDialogProps) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title="Transfer"
			description="Move money between two envelopes of one account."
		>
			<TransferForm
				accountId={accountId}
				fromEnvelopeId={fromEnvelopeId}
				onDone={() => onOpenChange(false)}
			/>
		</AppDialog>
	);
}

function TransferForm({
	accountId: fixedAccountId,
	fromEnvelopeId,
	onDone,
}: {
	accountId?: string;
	fromEnvelopeId?: string;
	onDone: () => void;
}) {
	const me = useMe();
	const scope = useAccountScope(fixedAccountId);
	const { minorUnits } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const create = useMutation(EnvelopeService.method.createTransfer);
	const [from, setFrom] = useState(fromEnvelopeId ?? "");
	const [to, setTo] = useState("");
	const [amount, setAmount] = useState<bigint | null>(null);
	const [date, setDate] = useState(todayIn(me.timezone));
	const [note, setNote] = useState("");
	const [errors, setErrors] = useState<Record<string, string>>({});
	const [formError, setFormError] = useState<string | null>(null);

	const currency = scope.account?.currencyCode ?? "";
	const groups = [{ envelopes: scope.envelopes }];

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setErrors({});
		setFormError(null);
		const next: Record<string, string> = {};
		if (from === "") next.from_envelope_id = "Pick the source envelope.";
		if (to === "") next.to_envelope_id = "Pick the target envelope.";
		if (from !== "" && from === to) {
			next.to_envelope_id = "Pick a different envelope.";
		}
		if (amount === null || amount <= 0n) {
			next.amount_minor = "Enter an amount above zero.";
		}
		if (Object.keys(next).length > 0 || amount === null) {
			setErrors(next);
			return;
		}
		try {
			await create.mutateAsync({
				fromEnvelopeId: from,
				toEnvelopeId: to,
				amountMinor: amount,
				occurredOn: date,
				note,
			});
		} catch (err) {
			const message = errorMessage(err, "Could not save the transfer.");
			const parsed = parseFieldError(message);
			if (parsed) setErrors({ [parsed.field]: parsed.text });
			else setFormError(message);
			return;
		}
		await invalidate();
		toast.success("Transfer saved");
		onDone();
	}

	return (
		<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
			{!fixedAccountId ? (
				<div className="space-y-1.5">
					<Label htmlFor="transfer-account">Account</Label>
					<AccountSelect
						id="transfer-account"
						accounts={scope.accounts}
						value={scope.accountId}
						onChange={(id) => {
							scope.setAccountId(id);
							setFrom("");
							setTo("");
						}}
					/>
				</div>
			) : null}
			<div className="space-y-1.5">
				<Label htmlFor="transfer-from">From</Label>
				<EnvelopeSelect
					id="transfer-from"
					value={from}
					onChange={setFrom}
					groups={groups}
					aria-invalid={errors.from_envelope_id ? true : undefined}
				/>
				{errors.from_envelope_id ? (
					<p role="alert" className="text-sm text-destructive">
						{errors.from_envelope_id}
					</p>
				) : null}
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="transfer-to">To</Label>
				<EnvelopeSelect
					id="transfer-to"
					value={to}
					onChange={setTo}
					groups={groups}
					aria-invalid={errors.to_envelope_id ? true : undefined}
				/>
				{errors.to_envelope_id ? (
					<p role="alert" className="text-sm text-destructive">
						{errors.to_envelope_id}
					</p>
				) : null}
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="transfer-amount">Amount</Label>
				<MoneyInput
					id="transfer-amount"
					value={amount}
					onChange={setAmount}
					minorUnits={minorUnits(currency)}
					currencyCode={currency}
					aria-invalid={errors.amount_minor ? true : undefined}
				/>
				{errors.amount_minor ? (
					<p role="alert" className="text-sm text-destructive">
						{errors.amount_minor}
					</p>
				) : null}
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="transfer-date">Date</Label>
				<Input
					id="transfer-date"
					type="date"
					value={date}
					onChange={(e) => setDate(e.target.value)}
				/>
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="transfer-note">Note</Label>
				<Input
					id="transfer-note"
					value={note}
					onChange={(e) => setNote(e.target.value)}
				/>
			</div>
			<FormError message={formError} />
			<Button
				type="submit"
				size="lg"
				className="w-full sm:w-fit"
				disabled={create.isPending || !scope.account}
			>
				Transfer
			</Button>
		</form>
	);
}
