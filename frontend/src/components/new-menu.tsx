import {
	ArrowLeftRightIcon,
	BanknoteIcon,
	PlusIcon,
	ReceiptIcon,
	RepeatIcon,
} from "lucide-react";
import { useNavigate } from "react-router";
import { Button } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { type NewAction, useUiStore } from "@/stores/ui-store";

type Item =
	| { action: NewAction; label: string; icon: typeof PlusIcon }
	| { to: string; label: string; icon: typeof PlusIcon };

const ITEMS: Item[] = [
	{ action: "expense", label: "Expense", icon: ReceiptIcon },
	{ action: "deposit", label: "Deposit", icon: BanknoteIcon },
	{ action: "transfer", label: "Transfer", icon: ArrowLeftRightIcon },
	{ to: "/recurring/new", label: "Recurring expense", icon: RepeatIcon },
];

/**
 * Header "+ New" menu. Expense opens its page. Deposit and transfer set
 * `newAction` in the UI store; `NewDialogs` (in the layout) renders them.
 */
export function NewMenu() {
	const openNew = useUiStore((s) => s.openNew);
	const navigate = useNavigate();
	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<Button size="lg">
					<PlusIcon /> New
				</Button>
			</DropdownMenuTrigger>
			<DropdownMenuContent align="end">
				{ITEMS.map((item) => {
					const { label, icon: Icon } = item;
					return (
						<DropdownMenuItem
							key={label}
							onSelect={() => {
								if ("to" in item) void navigate(item.to);
								else if (item.action === "expense")
									void navigate("/expenses/new");
								else openNew(item.action);
							}}
						>
							<Icon /> {label}
						</DropdownMenuItem>
					);
				})}
			</DropdownMenuContent>
		</DropdownMenu>
	);
}
