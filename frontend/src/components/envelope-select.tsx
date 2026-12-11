import { Fragment } from "react";
import {
	NativeSelect,
	NativeSelectOptGroup,
	NativeSelectOption,
} from "@/components/ui/native-select";

export type EnvelopeOption = { id: string; name: string };
export type EnvelopeGroup = {
	/** Group label, for example the account name. Omit for a flat list. */
	id?: string;
	label?: string;
	envelopes: EnvelopeOption[];
};

type EnvelopeSelectProps = {
	id?: string;
	value: string;
	onChange: (id: string) => void;
	groups: EnvelopeGroup[];
	placeholder?: string;
	/** Envelope ids that cannot be picked (already used in another row). */
	disabledIds?: ReadonlySet<string>;
	"aria-label"?: string;
	"aria-invalid"?: boolean;
};

/** Native select for envelopes, grouped by account when groups have labels. */
export function EnvelopeSelect({
	id,
	value,
	onChange,
	groups,
	placeholder = "Select envelope",
	disabledIds,
	...aria
}: EnvelopeSelectProps) {
	return (
		<NativeSelect
			className="w-full"
			id={id}
			value={value}
			onChange={(e) => onChange(e.target.value)}
			{...aria}
		>
			<NativeSelectOption value="">{placeholder}</NativeSelectOption>
			{groups.map((g, i) => {
				const options = g.envelopes.map((env) => (
					<NativeSelectOption
						key={env.id}
						value={env.id}
						disabled={disabledIds?.has(env.id) && env.id !== value}
					>
						{env.name}
					</NativeSelectOption>
				));
				return g.label ? (
					<NativeSelectOptGroup key={g.id ?? g.label} label={g.label}>
						{options}
					</NativeSelectOptGroup>
				) : (
					// biome-ignore lint/suspicious/noArrayIndexKey: unlabeled groups are unique by position
					<Fragment key={i}>{options}</Fragment>
				);
			})}
		</NativeSelect>
	);
}
