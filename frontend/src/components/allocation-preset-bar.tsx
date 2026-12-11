import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import { DepositService } from "@/gen/piggybank/v1/deposit_pb";
import { SplitPresetService } from "@/gen/piggybank/v1/split_preset_pb";
import { useInvalidateFinance } from "@/hooks/use-finance";
import {
	type AllocationItemInit,
	type AllocationRow,
	itemsToRows,
} from "@/lib/allocation";
import { errorMessage } from "@/lib/errors";

type Props = {
	accountId: string;
	/** Complete rows as request items (for "Save as preset"). */
	items: AllocationItemInit[];
	onLoadRows: (rows: AllocationRow[]) => void;
	/** "Repeat last deposit" also restores the amount. */
	onLoadTotal?: (amount: bigint) => void;
	/** Show "Repeat last deposit". */
	showRepeat?: boolean;
	/** Show "Save as preset". */
	showSave?: boolean;
	/** Load the default preset once, when the rows are still blank. */
	preloadDefault?: boolean;
	rowsBlank?: boolean;
};

/** "Load preset", "Repeat last deposit" and "Save as preset" for one account. */
export function AllocationPresetBar({
	accountId,
	items,
	onLoadRows,
	onLoadTotal,
	showRepeat = true,
	showSave = true,
	preloadDefault = false,
	rowsBlank = true,
}: Props) {
	const presets = useQuery(SplitPresetService.method.listSplitPresets, {
		accountId,
	});
	const last = useQuery(
		DepositService.method.listDeposits,
		{ accountId, pageSize: 1 },
		{ enabled: showRepeat },
	);
	const create = useMutation(SplitPresetService.method.createSplitPreset);
	const invalidate = useInvalidateFinance();
	const [saving, setSaving] = useState(false);
	const [name, setName] = useState("");
	const [isDefault, setIsDefault] = useState(false);
	const [error, setError] = useState<string | null>(null);

	const list = presets.data?.presets ?? [];
	const preloaded = useRef(false);
	useEffect(() => {
		if (!preloadDefault || preloaded.current || !presets.data) return;
		preloaded.current = true;
		const def = presets.data.presets.find((p) => p.isDefault);
		if (def && rowsBlank) onLoadRows(itemsToRows(def.items));
	}, [preloadDefault, presets.data, rowsBlank, onLoadRows]);
	const lastDeposit = last.data?.deposits[0];

	async function save() {
		setError(null);
		try {
			await create.mutateAsync({
				accountId,
				name: name.trim(),
				isDefault,
				items,
			});
		} catch (err) {
			setError(errorMessage(err, "Could not save preset."));
			return;
		}
		await invalidate();
		toast.success("Preset saved");
		setSaving(false);
		setName("");
		setIsDefault(false);
	}

	return (
		<div className="space-y-2">
			<div className="flex flex-wrap items-center gap-2">
				{list.length > 0 ? (
					<NativeSelect
						size="sm"
						aria-label="Load preset"
						value=""
						onChange={(e) => {
							const preset = list.find((p) => p.id === e.target.value);
							if (preset) onLoadRows(itemsToRows(preset.items));
						}}
					>
						<NativeSelectOption value="">Load preset</NativeSelectOption>
						{list.map((p) => (
							<NativeSelectOption key={p.id} value={p.id}>
								{p.name}
								{p.isDefault ? " (default)" : ""}
							</NativeSelectOption>
						))}
					</NativeSelect>
				) : null}
				{showRepeat && lastDeposit ? (
					<Button
						type="button"
						variant="outline"
						size="sm"
						onClick={() => {
							onLoadRows(itemsToRows(lastDeposit.items));
							if (lastDeposit.amount)
								onLoadTotal?.(lastDeposit.amount.amountMinor);
						}}
					>
						Repeat last deposit
					</Button>
				) : null}
				{showSave ? (
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={items.length === 0}
						onClick={() => setSaving((s) => !s)}
					>
						Save as preset
					</Button>
				) : null}
			</div>
			{saving ? (
				<div className="space-y-2 rounded-lg border p-2">
					<Label htmlFor="preset-name">Preset name</Label>
					<Input
						id="preset-name"
						value={name}
						onChange={(e) => setName(e.target.value)}
						maxLength={80}
					/>
					<div className="flex items-center gap-2">
						<Checkbox
							id="preset-default"
							checked={isDefault}
							onCheckedChange={(v) => setIsDefault(v === true)}
						/>
						<Label htmlFor="preset-default">Use as default</Label>
					</div>
					{error ? (
						<p role="alert" className="text-sm text-destructive">
							{error}
						</p>
					) : null}
					<Button
						type="button"
						size="sm"
						disabled={name.trim() === "" || create.isPending}
						onClick={() => void save()}
					>
						Save preset
					</Button>
				</div>
			) : null}
		</div>
	);
}
