import { useState } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { ComponentSource } from "../types/vela";
import { ManifestComponentSources } from "./ManifestComponentSources";

interface SourceEditorProps { value: ComponentSource; version: string; onChange: (source: ComponentSource) => void }

vi.mock("./OCIImageSourceEditor", () => ({
  OCIImageSourceEditor: ({ value, version, onChange }: SourceEditorProps) => <div>
    <span>OCI editor {version}</span>
    <button type="button" onClick={() => onChange({ ...value, imageRepository: "apps/updated" })}>Update OCI source</button>
  </div>,
}));
vi.mock("./GitLabPackageSourceEditor", () => ({
  GitLabPackageSourceEditor: ({ version }: SourceEditorProps) => <span>Package editor {version}</span>,
}));
vi.mock("./GitLabJobArtifactSourceEditor", () => ({
  GitLabJobArtifactSourceEditor: ({ version }: SourceEditorProps) => <span>Job editor {version}</span>,
}));
vi.mock("./GitLabContainerImageSourceEditor", () => ({
  GitLabContainerImageSourceEditor: ({ version }: SourceEditorProps) => <span>Image editor {version}</span>,
}));

const product = {
  id: "product-a",
  name: "Product A",
  targets: ["linux", "windows"],
  config: { ports: { web: 8080 }, custom: { preserve: true } },
  targetConfig: { linux: { templates: { "docker-compose.yml": "compose.tpl" } } },
  candidateApprovalRequired: true,
  components: [
    { id: "service", version: "2.4.1", targets: ["linux"], required: true, custom: "keep", source: { kind: "fixed-url", url: "https://artifacts.example/service.tgz" } },
    { id: "installer", version: "2.4.2", targets: ["windows"], source: { kind: "manual-upload", uploadId: "upload-1" } },
  ],
};

function Harness() {
  const [text, setText] = useState(JSON.stringify(product));
  return <>
    <ManifestComponentSources manifestText={text} onChange={setText} disabled={false} />
    <output data-testid="manifest">{text}</output>
  </>;
}
function manifest(): typeof product {
  return JSON.parse(screen.getByTestId("manifest").textContent || "null") as typeof product;
}
async function openComponentDrawer(id: string) {
  const row = screen.getByText(id).closest("tr");
  if (!row) throw new Error(`Row not found for ${id}`);
  await userEvent.setup().click(within(row).getByRole("button", { name: /配\s*置/ }));
}
async function choose(label: string, option: string) {
  await userEvent.setup().click(screen.getByRole("combobox", { name: label }));
  await userEvent.setup().click(screen.getByText(option, { selector: ".ant-select-item-option-content" }));
}

beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation((media: string) => ({ matches: false, media, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
});
afterEach(() => vi.clearAllMocks());

it.each(["{", "null", "[]", '{"components":{}}', '{"components":[null]}', '{"targets":"linux"}'])("shows an error instead of inventing a manifest for %s", (text) => {
  const onChange = vi.fn();
  render(<ManifestComponentSources manifestText={text} onChange={onChange} disabled={false} />);
  expect(screen.getByText("组件来源编辑器等待有效 Manifest")).toBeInTheDocument();
  expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
  expect(onChange).not.toHaveBeenCalled();
});

it("renders component table first and switches source kinds inside Drawer without carrying legacy fields", async () => {
  render(<Harness />);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  await openComponentDrawer("service");
  expect(screen.getByLabelText("固定下载地址")).toHaveValue("https://artifacts.example/service.tgz");
  await choose("组件来源类型", "OCI 镜像");
  expect(manifest()).toEqual({ ...product, components: [{ ...product.components[0], source: { kind: "oci-image" } }, product.components[1]] });
  expect(screen.getByText("OCI editor 2.4.1")).toBeInTheDocument();
  await userEvent.setup().click(screen.getByRole("button", { name: "Update OCI source" }));
  expect(manifest().components[0]?.source).toEqual({ kind: "oci-image", imageRepository: "apps/updated" });
  await choose("组件来源类型", "固定链接");
  expect(manifest().components[0]?.source).toEqual({ kind: "fixed-url" });
});

it.each([
  ["gitlab-package", "Package editor 2.4.1"],
  ["gitlab-job-artifact", "Job editor 2.4.1"],
  ["gitlab-container-image", "Image editor 2.4.1"],
])("uses the existing %s editor inside Drawer without changing its source", async (kind, label) => {
  const onChange = vi.fn();
  const text = JSON.stringify({ ...product, components: [{ ...product.components[0], source: { kind, providerId: "legacy", project: "group/service" } }] });
  render(<ManifestComponentSources manifestText={text} onChange={onChange} disabled={false} />);
  await openComponentDrawer("service");
  expect(screen.getByText(label)).toBeInTheDocument();
  expect(onChange).not.toHaveBeenCalled();
});

it("updates only the selected component source using collapsed advanced JSON editor", async () => {
  render(<Harness />);
  await openComponentDrawer("installer");
  await userEvent.setup().click(screen.getByText("高级来源 JSON"));
  const field = screen.getByRole("textbox", { name: "组件来源 JSON" });
  fireEvent.change(field, { target: { value: JSON.stringify({ kind: "manual-upload", uploadId: "upload-2", accept: [".exe"] }) } });
  fireEvent.blur(field);
  expect(manifest()).toEqual({ ...product, components: [product.components[0], { ...product.components[1], source: { kind: "manual-upload", uploadId: "upload-2", accept: [".exe"] } }] });
});

it("retains invalid source drafts and refuses kind changes through advanced JSON", async () => {
  const onChange = vi.fn();
  render(<ManifestComponentSources manifestText={JSON.stringify(product)} onChange={onChange} disabled={false} />);
  await openComponentDrawer("service");
  await userEvent.setup().click(screen.getByText("高级来源 JSON"));
  const field = screen.getByRole("textbox", { name: "组件来源 JSON" });
  fireEvent.change(field, { target: { value: "{" } });
  fireEvent.blur(field);
  expect(screen.getByText("请输入有效来源 JSON；修正后失焦即可应用。")).toBeInTheDocument();
  expect(field).toHaveValue("{");
  fireEvent.change(field, { target: { value: '{"kind":"oci-image"}' } });
  fireEvent.blur(field);
  expect(screen.getByText("请通过来源类型选择器切换 kind，避免保留不兼容字段。")).toBeInTheDocument();
  expect(onChange).not.toHaveBeenCalled();
});

it("selects component targets from the manifest and represents all platforms as an empty list", async () => {
  render(<Harness />);
  await openComponentDrawer("service");
  await choose("组件适用平台", "windows");
  expect(manifest().components[0]?.targets).toEqual(["linux", "windows"]);
  expect(manifest().components[0]?.source).toEqual(product.components[0]?.source);
  fireEvent.keyDown(screen.getByRole("combobox", { name: "组件适用平台" }), { key: "Escape" });
  fireEvent.keyDown(screen.getByRole("combobox", { name: "组件适用平台" }), { key: "Backspace" });
  fireEvent.keyDown(screen.getByRole("combobox", { name: "组件适用平台" }), { key: "Backspace" });
  expect(manifest().components[0]?.targets).toEqual([]);
  expect(manifest().components[1]).toEqual(product.components[1]);
});

it("disables controls and blocks child callbacks while read-only", async () => {
  const onChange = vi.fn();
  const text = JSON.stringify({ ...product, components: [{ ...product.components[0], source: { kind: "oci-image" } }] });
  render(<ManifestComponentSources manifestText={text} onChange={onChange} disabled />);
  await openComponentDrawer("service");
  expect(screen.getByRole("combobox", { name: "组件来源类型" })).toBeDisabled();
  expect(screen.getByRole("combobox", { name: "组件适用平台" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "Update OCI source" }));
  expect(onChange).not.toHaveBeenCalled();
});

it("does not let a disabled JSON field commit a pending draft", async () => {
  const onChange = vi.fn();
  const text = JSON.stringify(product);
  const { rerender } = render(<ManifestComponentSources manifestText={text} onChange={onChange} disabled={false} />);
  await openComponentDrawer("service");
  await userEvent.setup().click(screen.getByText("高级来源 JSON"));
  const field = screen.getByRole("textbox", { name: "组件来源 JSON" });
  fireEvent.change(field, { target: { value: '{"kind":"fixed-url","url":"https://artifacts.example/updated"}' } });
  rerender(<ManifestComponentSources manifestText={text} onChange={onChange} disabled />);
  fireEvent.blur(field);
  expect(onChange).not.toHaveBeenCalled();
});
