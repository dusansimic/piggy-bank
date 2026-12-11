import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// Ports come from mise (auto ports per worktree): WEB_PORT and API_PORT.
const apiTarget = `http://127.0.0.1:${process.env.API_PORT ?? "8080"}`;

export default defineConfig({
	plugins: [react(), tailwindcss()],
	resolve: {
		alias: { "@": path.resolve(import.meta.dirname, "src") },
	},
	server: {
		host: "127.0.0.1",
		proxy: {
			"/piggybank.v1.": apiTarget,
			"/auth/": apiTarget,
		},
	},
});
