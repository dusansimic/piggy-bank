import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { type Account, AccountSchema } from "@/gen/piggybank/v1/account_pb";
import {
	type Session,
	SessionSchema,
	type User,
	UserSchema,
} from "@/gen/piggybank/v1/auth_pb";
import {
	AccountKind,
	type Envelope,
	EnvelopeSchema,
	UserRole,
} from "@/gen/piggybank/v1/common_pb";

export function fakeUser(init: MessageInitShape<typeof UserSchema> = {}): User {
	return create(UserSchema, {
		id: "u1",
		username: "alice",
		role: UserRole.USER,
		timezone: "Europe/Belgrade",
		weekStart: 1,
		hasPassword: true,
		...init,
	});
}

export function fakeSession(
	init: MessageInitShape<typeof SessionSchema> = {},
): Session {
	return create(SessionSchema, {
		id: "s1",
		userAgent: "Firefox",
		ip: "10.0.0.1",
		current: false,
		...init,
	});
}

export const CURRENCIES = [
	{ code: "RSD", name: "Serbian Dinar", minorUnits: 2 },
	{ code: "EUR", name: "Euro", minorUnits: 2 },
	{ code: "JPY", name: "Yen", minorUnits: 0 },
];

export function fakeEnvelope(
	init: MessageInitShape<typeof EnvelopeSchema> = {},
): Envelope {
	return create(EnvelopeSchema, {
		id: "e1",
		accountId: "a1",
		name: "Food",
		color: "green",
		balance: { amountMinor: 0n, currencyCode: "RSD" },
		...init,
	} as MessageInitShape<typeof EnvelopeSchema>);
}

export function fakeAccount(
	init: MessageInitShape<typeof AccountSchema> = {},
): Account {
	return create(AccountSchema, {
		id: "a1",
		name: "Cash",
		kind: AccountKind.CASH,
		currencyCode: "RSD",
		balance: { amountMinor: 0n, currencyCode: "RSD" },
		...init,
	} as MessageInitShape<typeof AccountSchema>);
}
