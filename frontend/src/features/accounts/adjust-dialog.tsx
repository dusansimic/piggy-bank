import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";
import { toast } from "sonner";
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

type AdjustDialogProps = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	accountId: string;
	envelopeId?: string;
};

export function AdjustDialog({
	open,
	onOpenChange,
	accountId,
	envelopeId,
}: AdjustDialogProps) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title="Adjust balance"
			description="Add or remove money without a deposit or expense. Use a minus sign to remove."
		>
			<AdjustForm
				accountId={accountId}
				envelopeId={envelopeId}
				onDone={() => onOpenChange(false)}
			/>
		</AppDialog>
	);
}

function AdjustForm({
	accountId,
	envelopeId,
	onDone,
}: {
	accountId: string;
	envelopeId?: string;
	onDone: () => void;
}) {
	const me = useMe();
	const scope = useAccountScope(accountId);
	const { minorUnits } = useCurrencies();
	const invalidate = useInvalidateFinance();
	const create = useMutation(EnvelopeService.method.createAdjustment);
	const [envelope, setEnvelope] = useState(envelopeId ?? "");
	const [amount, setAmount] = useState<bigint | null>(null);
	const [date, setDate] = useState(todayIn(me.timezone));
	const [note, setNote] = useState("");
	const [errors, setErrors] = useState<Record<string, string>>({});
	const [formError, setFormError] = useState<string | null>(null);
	const currency = scope.account?.currencyCode ?? "";

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setErrors({});
		setFormError(null);
		const next: Record<string, string> = {};
		if (envelope === "") next.envelope_id = "Pick an envelope.";
		if (amount === null || amount === 0n) {
			next.amount_minor = "Enter an amount that is not zero.";
		}
		if (note.trim() === "") next.note = "A note is required.";
		if (Object.keys(next).length > 0 || amount === null) {
			setErrors(next);
			return;
		}
		try {
			await create.mutateAsync({
				envelopeId: envelope,
				amountMinor: amount,
				occurredOn: date,
				note: note.trim(),
			});
		} catch (err) {
			const message = errorMessage(err, "Could not save the adjustment.");
			const parsed = parseFieldError(message);
			if (parsed) setErrors({ [parsed.field]: parsed.text });
			else setFormError(message);
			return;
		}
		await invalidate();
		toast.success("Adjustment saved");
		onDone();
	}

	const fieldError = (name: string) =>
		errors[name] ? (
			<p role="alert" className="text-sm text-destructive">
				{errors[name]}
			</p>
		) : null;

	return (
		<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
			<div className="space-y-1.5">
				<Label htmlFor="adjust-envelope">Envelope</Label>
				<EnvelopeSelect
					id="adjust-envelope"
					value={envelope}
					onChange={setEnvelope}
					groups={[{ envelopes: scope.envelopes }]}
					aria-invalid={errors.envelope_id ? true : undefined}
				/>
				{fieldError("envelope_id")}
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="adjust-amount">Amount (+ or -)</Label>
				<MoneyInput
					id="adjust-amount"
					value={amount}
					onChange={setAmount}
					minorUnits={minorUnits(currency)}
					currencyCode={currency}
					aria-invalid={errors.amount_minor ? true : undefined}
				/>
				{fieldError("amount_minor")}
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="adjust-date">Date</Label>
				<Input
					id="adjust-date"
					type="date"
					value={date}
					onChange={(e) => setDate(e.target.value)}
				/>
			</div>
			<div className="space-y-1.5">
				<Label htmlFor="adjust-note">Note (required)</Label>
				<Input
					id="adjust-note"
					value={note}
					onChange={(e) => setNote(e.target.value)}
					aria-invalid={errors.note ? true : undefined}
				/>
				{fieldError("note")}
			</div>
			<FormError message={formError} />
			<Button
				type="submit"
				size="lg"
				className="w-full sm:w-fit"
				disabled={create.isPending}
			>
				Save adjustment
			</Button>
		</form>
	);
}
