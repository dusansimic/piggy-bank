import {
	LandmarkIcon,
	LayoutDashboardIcon,
	ReceiptIcon,
	RepeatIcon,
	SettingsIcon,
	ShieldIcon,
} from "lucide-react";

export type NavItem = {
	to: string;
	label: string;
	icon: typeof SettingsIcon;
	adminOnly?: boolean;
};

export const NAV_ITEMS: NavItem[] = [
	{ to: "/", label: "Dashboard", icon: LayoutDashboardIcon },
	{ to: "/accounts", label: "Accounts", icon: LandmarkIcon },
	{ to: "/expenses", label: "Expenses", icon: ReceiptIcon },
	{ to: "/recurring", label: "Recurring", icon: RepeatIcon },
	{ to: "/settings", label: "Settings", icon: SettingsIcon },
	{ to: "/admin", label: "Admin", icon: ShieldIcon, adminOnly: true },
];
