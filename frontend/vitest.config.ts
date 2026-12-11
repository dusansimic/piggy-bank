import { defineConfig, mergeConfig } from "vitest/config";
import viteConfig from "./vite.config.ts";

export default mergeConfig(
	viteConfig,
	defineConfig({
		test: {
			environment: "jsdom",
			globals: true,
			setupFiles: ["./src/test/setup.ts"],
			include: ["src/**/*.test.{ts,tsx}"],
			coverage: {
				provider: "v8",
				reporter: ["text", "lcov"],
				include: ["src/**/*.{ts,tsx}"],
				exclude: [
					"src/gen/**",
					"src/components/ui/**",
					"src/test/**",
					"src/**/*.test.*",
				],
			},
		},
	}),
);
