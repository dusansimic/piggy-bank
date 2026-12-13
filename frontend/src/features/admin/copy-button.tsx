import { toast } from "sonner";
import { Button } from "@/components/ui/button";

export function CopyButton({
	value,
	label = "Copy",
	disabled,
}: {
	value: string;
	label?: string;
	disabled?: boolean;
}) {
	return (
		<Button
			type="button"
			variant="outline"
			size="sm"
			disabled={disabled}
			onClick={() => {
				navigator.clipboard
					.writeText(value)
					.then(() => toast.success("Copied"))
					.catch(() => toast.error("Could not copy"));
			}}
		>
			{label}
		</Button>
	);
}
