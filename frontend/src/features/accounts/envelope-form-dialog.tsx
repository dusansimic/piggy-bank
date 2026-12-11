import { useMutation } from "@connectrpc/connect-query";
import { useState } from "react";
import { toast } from "sonner";
import { AppDialog } from "@/components/app-dialog";
import { FormError } from "@/components/form-error";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { Envelope } from "@/gen/piggybank/v1/common_pb";
import { EnvelopeService } from "@/gen/piggybank/v1/envelope_pb";
import { useInvalidateFinance } from "@/hooks/use-finance";
import { errorMessage } from "@/lib/errors";
import { parseFieldError } from "@/lib/field-errors";
import { dotClass, PALETTE } from "@/lib/palette";
import { cn } from "@/lib/utils";

type Props = {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	accountId: string;
	/** Edit this envelope. Without it the dialog creates one. */
	envelope?: Envelope;
};

export function EnvelopeFormDialog({
	open,
	onOpenChange,
	accountId,
	envelope,
}: Props) {
	return (
		<AppDialog
			open={open}
			onOpenChange={onOpenChange}
			title={envelope ? "Rename envelope" : "New envelope"}
			className="sm:max-w-md"
		>
			<EnvelopeForm
				accountId={accountId}
				envelope={envelope}
				onDone={() => onOpenChange(false)}
			/>
		</AppDialog>
	);
}

function EnvelopeForm({
	accountId,
	envelope,
	onDone,
}: {
	accountId: string;
	envelope?: Envelope;
	onDone: () => void;
}) {
	const invalidate = useInvalidateFinance();
	const create = useMutation(EnvelopeService.method.createEnvelope);
	const update = useMutation(EnvelopeService.method.updateEnvelope);
	const [name, setName] = useState(envelope?.name ?? "");
	const [color, setColor] = useState(envelope?.color || "slate");
	const [nameError, setNameError] = useState<string>();
	const [formError, setFormError] = useState<string | null>(null);

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setNameError(undefined);
		setFormError(null);
		if (name.trim() === "") return setNameError("Enter a name.");
		try {
			if (envelope) {
				await update.mutateAsync({
					envelopeId: envelope.id,
					name: name.trim(),
					color,
				});
			} else {
				await create.mutateAsync({ accountId, name: name.trim(), color });
			}
		} catch (err) {
			const message = errorMessage(err, "Could not save the envelope.");
			const parsed = parseFieldError(message);
			if (parsed?.field === "name") setNameError(parsed.text);
			else setFormError(message);
			return;
		}
		await invalidate();
		toast.success("Envelope saved");
		onDone();
	}

	return (
		<form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
			<div className="space-y-1.5">
				<Label htmlFor="envelope-name">Name</Label>
				<Input
					id="envelope-name"
					value={name}
					onChange={(e) => setName(e.target.value)}
					aria-invalid={nameError ? true : undefined}
				/>
				{nameError ? (
					<p role="alert" className="text-sm text-destructive">
						{nameError}
					</p>
				) : null}
			</div>
			<fieldset className="space-y-1.5">
				<legend className="text-sm font-medium">Color</legend>
				<div className="flex flex-wrap gap-2">
					{PALETTE.map((c) => (
						<button
							key={c}
							type="button"
							aria-label={c}
							aria-pressed={color === c}
							onClick={() => setColor(c)}
							className={cn(
								"size-8 rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
								dotClass(c),
								color === c &&
									"ring-2 ring-foreground ring-offset-2 ring-offset-background",
							)}
						/>
					))}
				</div>
			</fieldset>
			<FormError message={formError} />
			<Button
				type="submit"
				size="lg"
				disabled={create.isPending || update.isPending}
			>
				Save
			</Button>
		</form>
	);
}
