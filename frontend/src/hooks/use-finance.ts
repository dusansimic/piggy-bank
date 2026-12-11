import { useQuery } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useState } from "react";
import { AccountService } from "@/gen/piggybank/v1/account_pb";
import type { Currency } from "@/gen/piggybank/v1/currency_pb";
import { CurrencyService } from "@/gen/piggybank/v1/currency_pb";
import { formatMoney } from "@/lib/money";

const FINANCE_SERVICES = new Set([
	"piggybank.v1.AccountService",
	"piggybank.v1.DepositService",
	"piggybank.v1.ExpenseService",
	"piggybank.v1.LimitService",
	"piggybank.v1.RecurringExpenseService",
	"piggybank.v1.SplitPresetService",
]);

/**
 * Returns a function that refetches all money related queries (accounts,
 * activity, deposits, expenses, limit usage, presets). Call it after every
 * mutation that writes ledger data.
 */
export function useInvalidateFinance() {
	const qc = useQueryClient();
	return useCallback(
		() =>
			qc.invalidateQueries({
				predicate: (q) => {
					const key = q.queryKey[1] as { serviceName?: string } | undefined;
					return FINANCE_SERVICES.has(key?.serviceName ?? "");
				},
			}),
		[qc],
	);
}

/** Currencies by code. Falls back to 2 minor units until loaded. */
export function useCurrencies() {
	const { data } = useQuery(
		CurrencyService.method.listCurrencies,
		{},
		{ staleTime: Number.POSITIVE_INFINITY },
	);
	const list = data?.currencies;
	const byCode = useMemo(() => {
		const map = new Map<string, Currency>();
		for (const c of list ?? []) map.set(c.code, c);
		return map;
	}, [list]);
	const minorUnits = useCallback(
		(code: string) => byCode.get(code)?.minorUnits ?? 2,
		[byCode],
	);
	const format = useCallback(
		(amount: bigint, code: string) =>
			formatMoney(amount, code, minorUnits(code)),
		[minorUnits],
	);
	return { currencies: list ?? [], byCode, minorUnits, format };
}

/** Active (not archived) accounts with their envelopes. */
export function useAccounts(includeArchived = false) {
	return useQuery(AccountService.method.listAccounts, { includeArchived });
}

/** Value that follows `value` after `ms` without changes. */
export function useDebounced<T>(value: T, ms: number): T {
	const [debounced, setDebounced] = useState(value);
	useEffect(() => {
		const id = setTimeout(() => setDebounced(value), ms);
		return () => clearTimeout(id);
	}, [value, ms]);
	return debounced;
}
