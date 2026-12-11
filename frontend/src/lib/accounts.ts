import { AccountKind } from "@/gen/piggybank/v1/common_pb";

export const KIND_LABELS: Record<number, string> = {
	[AccountKind.UNSPECIFIED]: "Unknown",
	[AccountKind.CASH]: "Cash",
	[AccountKind.DEBIT]: "Debit",
	[AccountKind.SAVINGS]: "Savings",
	[AccountKind.INVESTMENT]: "Investment",
};

export const KIND_CHOICES: AccountKind[] = [
	AccountKind.CASH,
	AccountKind.DEBIT,
	AccountKind.SAVINGS,
	AccountKind.INVESTMENT,
];
