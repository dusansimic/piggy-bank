import { create } from "zustand";
import {
	createJSONStorage,
	persist,
	type StateStorage,
} from "zustand/middleware";

export type Theme = "dark" | "light";
export type NewAction = "expense" | "deposit" | "transfer";

// localStorage can throw (private mode, blocked storage). Fall back to memory.
const safeStorage: StateStorage = {
	getItem: (name) => {
		try {
			return localStorage.getItem(name);
		} catch {
			return null;
		}
	},
	setItem: (name, value) => {
		try {
			localStorage.setItem(name, value);
		} catch {
			// ignore
		}
	},
	removeItem: (name) => {
		try {
			localStorage.removeItem(name);
		} catch {
			// ignore
		}
	},
};

type UiState = {
	theme: Theme;
	setTheme: (theme: Theme) => void;
	toggleTheme: () => void;
	/** Set by the "+ New" menu. Later phases render the matching dialog. */
	newAction: NewAction | null;
	openNew: (action: NewAction) => void;
	closeNew: () => void;
	/** Account of the last saved expense line. Used to order pickers. */
	lastExpenseAccountId: string | null;
	setLastExpenseAccountId: (id: string) => void;
};

export const useUiStore = create<UiState>()(
	persist(
		(set) => ({
			theme: "dark",
			setTheme: (theme) => set({ theme }),
			toggleTheme: () =>
				set((s) => ({ theme: s.theme === "dark" ? "light" : "dark" })),
			newAction: null,
			openNew: (action) => set({ newAction: action }),
			closeNew: () => set({ newAction: null }),
			lastExpenseAccountId: null,
			setLastExpenseAccountId: (id) => set({ lastExpenseAccountId: id }),
		}),
		{
			name: "pb-ui",
			storage: createJSONStorage(() => safeStorage),
			partialize: (s) => ({
				theme: s.theme,
				lastExpenseAccountId: s.lastExpenseAccountId,
			}),
		},
	),
);

export function applyTheme(theme: Theme) {
	document.documentElement.classList.toggle("dark", theme === "dark");
}

// Keep the <html> class in sync with the store.
applyTheme(useUiStore.getState().theme);
useUiStore.subscribe((s) => applyTheme(s.theme));
