import react from "@vitejs/plugin-react";
import path from "node:path";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "./src"),
    },
  },
  server: {
    port: 5173,
  },
  build: {
    rolldownOptions: {
      output: {
        strictExecutionOrder: true,
        codeSplitting: {
          includeDependenciesRecursively: false,
          groups: [
            {
              name: "react-runtime",
              test: /node_modules[\\/](?:react|react-dom|scheduler)[\\/]/,
              priority: 50,
            },
            {
              name: "antd-data",
              test: /node_modules[\\/]antd[\\/](?:es|lib)[\\/](?:table|list|descriptions|pagination|empty|tag|badge)[\\/]/,
              priority: 45,
            },
            {
              name: "antd-components",
              test: /node_modules[\\/]antd[\\/]/,
              priority: 40,
            },
            {
              name: "antd-foundation",
              test: /node_modules[\\/]@ant-design[\\/]/,
              priority: 30,
            },
            {
              name: "antd-primitives",
              test: /node_modules[\\/](?:rc-[^\\/]+|@rc-component)[\\/]/,
              priority: 20,
            },
            {
              name: "motion",
              test: /node_modules[\\/](?:framer-motion|motion-dom|motion-utils)[\\/]/,
              priority: 10,
            },
            {
              name: "vendor",
              test: /node_modules[\\/]/,
              minSize: 24 * 1024,
            },
          ],
        },
      },
    },
  },
  test: {
    environment: "jsdom",
    maxWorkers: 2,
    setupFiles: "./src/test/setup.ts",
    globals: true,
    include: ["src/**/*.test.{ts,tsx}"],
    exclude: ["tests/e2e/**", "node_modules/**", "dist/**"],
  },
});
