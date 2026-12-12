import { defineConfig } from "vitest/config";
export default defineConfig({
  test: {
    include: ["src/**/*.test.ts"],
    environment: "node",
    css: true,
    // Shared self-hosted runners run several jobs at once; 5 s default timed out cold imports.
    testTimeout: 20000,
    hookTimeout: 20000,
  },
});
