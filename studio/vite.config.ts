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
              name: "antd-form",
              test: /node_modules[\\/]antd[\\/](?:es|lib)[\\/](?:form|input|input-number|select|radio|switch|checkbox|upload|auto-complete|cascader|date-picker|slider|transfer)[\\/]/,
              priority: 44,
            },
            {
              name: "antd-overlay",
              test: /node_modules[\\/]antd[\\/](?:es|lib)[\\/](?:modal|drawer|dropdown|tooltip|popover|popconfirm|message|notification)[\\/]/,
              priority: 43,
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
            {
              name: "app-products",
              test: /src[\\/]components[\\/](?:ProductsWorkbenchPage|OverlaysPanel|ProductConfigFilesPanel|ManifestComponentSources|ManifestTargetAndDefaultsEditor|AdvancedWorkloadEditor)\.(?:ts|tsx)$/,
              priority: 15,
            },
            {
              name: "app-builds",
              test: /src[\\/]components[\\/](?:CreateBuildPage|BuildsPage|BuildDrawer|BuildExecutionGraph|BuildChannelGate|BuildQAQualification|GitLabPackageSourceEditor|GitLabJobArtifactSourceEditor|GitLabContainerImageSourceEditor|OCIImageSourceEditor)\.(?:ts|tsx)$/,
              priority: 14,
            },
            {
              name: "app-releases-delivery",
              test: /src[\\/]components[\\/](?:ProductReleasePage|ComponentDeliveryPage|ArtifactStoragePage|OCIRegistryPage)\.(?:ts|tsx)$/,
              priority: 13,
            },
            {
              name: "app-integrations-governance",
              test: /src[\\/]components[\\/](?:GitLabProjectHubPage|GitLabIntegrationPage|GitLabProviderSettingsPanel|AutomationWorkflowPage|AutomationWorkflowNodeCard|AutomationWorkflowEdgeEditor|AutomationWorkflowPreview|NotificationRoutingPage|SecuritySettingsPage|SecretReferencePage|UserManagementPage|OperationsViews)\.(?:ts|tsx)$/,
              priority: 12,
            },
          ],
        },
      },
    },
  },
  test: {
    environment: "jsdom",
    maxWorkers: 2,
    testTimeout: 15_000,
    setupFiles: "./src/test/setup.ts",
    globals: true,
    include: ["src/**/*.test.{ts,tsx}"],
    exclude: ["tests/e2e/**", "node_modules/**", "dist/**"],
  },
});
