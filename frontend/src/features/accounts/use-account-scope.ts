import { useState } from "react";
import type { Account } from "@/gen/piggybank/v1/account_pb";
import type { Envelope } from "@/gen/piggybank/v1/common_pb";
import { useAccounts } from "@/hooks/use-finance";

/**
 * Account picked in a dialog. Starts with `initialId` or the first account.
 * `envelopes` are the active envelopes of the picked account.
 */
export function useAccountScope(initialId?: string) {
	const query = useAccounts();
	const accounts: Account[] = query.data?.accounts ?? [];
	const [pickedId, setPickedId] = useState(initialId ?? "");
	const account =
		accounts.find((a) => a.id === pickedId) ??
		(initialId ? undefined : accounts[0]);
	const envelopes: Envelope[] = (account?.envelopes ?? []).filter(
		(e) => !e.archived,
	);
	return {
		loading: query.isPending,
		accounts,
		account,
		accountId: account?.id ?? "",
		envelopes,
		setAccountId: setPickedId,
	};
}
