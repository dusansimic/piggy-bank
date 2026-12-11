import { DepositDialog } from "@/features/accounts/deposit-dialog";
import { TransferDialog } from "@/features/accounts/transfer-dialog";
import { useUiStore } from "@/stores/ui-store";

/** Renders the dialog chosen in the "+ New" menu (deposit, transfer). */
export function NewDialogs() {
	const action = useUiStore((s) => s.newAction);
	const close = useUiStore((s) => s.closeNew);
	return (
		<>
			{action === "deposit" ? (
				<DepositDialog open onOpenChange={(o) => !o && close()} />
			) : null}
			{action === "transfer" ? (
				<TransferDialog open onOpenChange={(o) => !o && close()} />
			) : null}
		</>
	);
}
