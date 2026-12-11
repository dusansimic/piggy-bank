import {
	NativeSelect,
	NativeSelectOption,
} from "@/components/ui/native-select";
import type { Account } from "@/gen/piggybank/v1/account_pb";

type AccountSelectProps = {
	id?: string;
	accounts: Account[];
	value: string;
	onChange: (id: string) => void;
	"aria-label"?: string;
};

export function AccountSelect({
	id,
	accounts,
	value,
	onChange,
	...aria
}: AccountSelectProps) {
	return (
		<NativeSelect
			className="w-full"
			id={id}
			value={value}
			onChange={(e) => onChange(e.target.value)}
			{...aria}
		>
			{value === "" ? (
				<NativeSelectOption value="">Select account</NativeSelectOption>
			) : null}
			{accounts.map((a) => (
				<NativeSelectOption key={a.id} value={a.id}>
					{a.name} ({a.currencyCode})
				</NativeSelectOption>
			))}
		</NativeSelect>
	);
}
