import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearAuthState } from "../lib/api";
import type { ProductRelease } from "../lib/releaseApi";
import type { AuthState, Product } from "../types/vela";
import { formatChannelLabel } from "../lib/statusLabels";
import { ProductReleasePage } from "./ProductReleasePage";

const product: Product = { id: "product-a", name: "Release product", targets: ["linux"] };
const release: ProductRelease = {
  id: "release-a",
  productId: product.id,
  version: "2.4.0",
  targetChannel: "beta",
  targetPlatforms: ["linux"],
  createdBy: "release-creator",
  docsStatus: "approved",
  artifactsStatus: "ready",
  repackageStatus: "succeeded",
  releaseStatus: "open",
  revision: 31,
  productNotesRevision: 3,
  engineeringNotesRevision: 7,
  productNotes: { releaseTitle: "Saved title", releaseNotesMarkdown: "Saved product notes", upgradeNotice: "Read upgrade guide", audience: "Administrators", changeItems: [{ type: "feature", text: "Improved exports" }], confirmed: false },
  engineeringNotes: { migrationGuide: "Saved migration", noMigrationRequired: false, breakingChanges: ["Old API removed"], noBreakingChanges: false, rollbackGuide: "Restore snapshot", minDependencies: "Docker 27", baselineComponentCommits: { api: "abc123" }, confirmed: false },
  boundBuilds: [{ target: "linux", sourceQaBuildId: "qa-source", sourceQaSha256: "a".repeat(64), buildLockHash: "b".repeat(64), driftStatus: "none", repackageStatus: "succeeded", repackagedBuildId: "repackage-a", finalSha256: "c".repeat(64), smokeVerifiedAt: "2026-12-05T10:00:00Z" }],
};

type MutationHandler = (path: string, options: RequestInit) => Response;
function installHTTP(item: ProductRelease, mutate?: MutationHandler) {
  const http = vi.fn<typeof fetch>(async (input, options = {}) => {
    const url = new URL(String(input));
    const path = url.pathname;
    if (!options.method || options.method === "GET") {
      if (path === "/api/product-releases" && url.searchParams.get("productId") === product.id) return new Response(JSON.stringify([item]), { status: 200 });
      if (path === "/api/products/product-a/channels") return new Response(JSON.stringify({ pointers: [], policies: [] }), { status: 200 });
      if (path === "/api/secret-references") return new Response("[]", { status: 200 });
    }
    if (mutate) return mutate(path, options);
    throw new Error(`Unexpected HTTP request: ${options.method || "GET"} ${url.pathname}${url.search}`);
  });
  vi.stubGlobal("fetch", http);
  return http;
}

async function openRelease(item = release, auth: AuthState = { token: "admin-token", role: "admin" }, onDirtyChange?: (dirty: boolean) => void) {
  const user = userEvent.setup();
  render(<ProductReleasePage products={[product]} builds={[]} auth={auth} onDirtyChange={onDirtyChange} />);
  await user.click(await screen.findByRole("button", { name: `${item.version} / ${formatChannelLabel(item.targetChannel)}` }));
  await waitFor(() => expect(screen.getByLabelText("发布标题")).toHaveValue(item.productNotes?.releaseTitle));
  return user;
}

beforeEach(() => {
  clearAuthState();
  vi.stubGlobal("matchMedia", vi.fn().mockImplementation((media: string): MediaQueryList => ({ matches: false, media, onchange: null, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } })));
});
afterEach(() => {
  cleanup();
  clearAuthState();
  vi.unstubAllGlobals();
});

describe("independent release documentation revisions", () => {
  it.each([
    { first: "product", firstButton: "保存产品说明", secondButton: "保存研发说明", firstRevision: "expectedProductNotesRevision", secondRevision: "expectedEngineeringNotesRevision", firstExpected: 3, secondExpected: 7 },
    { first: "engineering", firstButton: "保存研发说明", secondButton: "保存产品说明", firstRevision: "expectedEngineeringNotesRevision", secondRevision: "expectedProductNotesRevision", firstExpected: 7, secondExpected: 3 },
  ])("saves $first first without sending the other revision or discarding the other unsaved draft", async ({ first, firstButton, secondButton, firstRevision, secondRevision, firstExpected, secondExpected }) => {
    const payloads: { path: string; method?: string; body: Record<string, unknown> }[] = [];
    let current = structuredClone(release);
    installHTTP(release, (path, options) => {
      const body = JSON.parse(String(options.body)) as Record<string, unknown>;
      payloads.push({ path, method: options.method, body });
      if (path.endsWith("/product-notes")) current = { ...current, revision: current.revision + 1, productNotesRevision: current.productNotesRevision + 1, productNotes: { ...current.productNotes!, releaseTitle: "Product draft title", releaseNotesMarkdown: "Product draft markdown" } };
      else if (path.endsWith("/engineering-notes")) current = { ...current, revision: current.revision + 1, engineeringNotesRevision: current.engineeringNotesRevision + 1, engineeringNotes: { ...current.engineeringNotes!, migrationGuide: "Engineering draft migration" } };
      else throw new Error(`Unexpected mutation: ${path}`);
      return new Response(JSON.stringify(current), { status: 200 });
    });
    const dirty = vi.fn();
    const user = await openRelease(release, undefined, dirty);
    await user.click(screen.getByRole("button", { name: "发布说明" }));
    for (const name of ["编辑产品说明", "编辑研发说明"]) await user.click(screen.getByRole("button", { name }));
    for (const [label, value] of [["发布标题", "Product draft title"], ["发布说明（Markdown）", "Product draft markdown"], ["迁移指南", "Engineering draft migration"]]) {
      fireEvent.change(screen.getByLabelText(label!), { target: { value: value! } });
    }
    await user.click(screen.getByRole("button", { name: firstButton }));
    await waitFor(() => expect(payloads).toHaveLength(1));
    await waitFor(() => expect(screen.getByRole("button", { name: firstButton.replace("保存", "编辑") })).toBeEnabled());
    expect(dirty).toHaveBeenLastCalledWith(true);
    expect(payloads[0]?.body[firstRevision]).toBe(firstExpected);
    expect(payloads[0]?.body).not.toHaveProperty(secondRevision);
    expect(payloads[0]?.body).not.toHaveProperty("expectedRevision");
    expect(screen.getByLabelText("发布标题")).toHaveValue("Product draft title");
    expect(screen.getByLabelText("发布说明（Markdown）")).toHaveValue("Product draft markdown");
    expect(screen.getByLabelText("迁移指南")).toHaveValue("Engineering draft migration");

    await user.click(screen.getByRole("button", { name: secondButton }));
    await waitFor(() => expect(payloads).toHaveLength(2));
    await waitFor(() => expect(screen.getByRole("button", { name: secondButton.replace("保存", "编辑") })).toBeEnabled());
    expect(dirty).toHaveBeenLastCalledWith(false);
    const productRequest = payloads.find((request) => request.path.endsWith("/product-notes"));
    const engineeringRequest = payloads.find((request) => request.path.endsWith("/engineering-notes"));
    expect(productRequest).toEqual({ path: "/api/product-releases/release-a/product-notes", method: "PUT", body: { expectedProductNotesRevision: 3, ...release.productNotes, releaseTitle: "Product draft title", releaseNotesMarkdown: "Product draft markdown" } });
    expect(engineeringRequest).toEqual({ path: "/api/product-releases/release-a/engineering-notes", method: "PUT", body: { expectedEngineeringNotesRevision: 7, ...release.engineeringNotes, migrationGuide: "Engineering draft migration" } });
    expect(payloads[1]?.body[secondRevision]).toBe(secondExpected);
    expect(payloads[1]?.body).not.toHaveProperty(firstRevision);
    expect(screen.queryByText("RELEASE_REVISION_CONFLICT")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: firstButton.replace("保存", "编辑") }));
    await user.click(screen.getByRole("button", { name: firstButton }));
    await waitFor(() => expect(payloads).toHaveLength(3));
    await waitFor(() => expect(screen.getByRole("button", { name: firstButton.replace("保存", "编辑") })).toBeEnabled());
    expect(payloads[2]?.body[firstRevision]).toBe(firstExpected + 1);
  });

  it.each([
    { first: "product", firstButton: "保存产品说明", otherButton: "保存研发说明", draftLabel: "迁移指南", revisionKey: "expectedEngineeringNotesRevision", revision: 7 },
    { first: "engineering", firstButton: "保存研发说明", otherButton: "保存产品说明", draftLabel: "发布标题", revisionKey: "expectedProductNotesRevision", revision: 3 },
  ])("retains the other block's original revision when a $first save returns a concurrent server edit", async ({ first, firstButton, otherButton, draftLabel, revisionKey, revision }) => {
    const payloads: Record<string, unknown>[] = [];
    installHTTP(release, (path, options) => {
      payloads.push(JSON.parse(String(options.body)) as Record<string, unknown>);
      if (payloads.length === 1) {
        expect(path).toBe(`/api/product-releases/release-a/${first}-notes`);
        return new Response(JSON.stringify({ ...release, revision: 40, productNotesRevision: 11, engineeringNotesRevision: 19, productNotes: { ...release.productNotes, releaseTitle: "Concurrent product edit" }, engineeringNotes: { ...release.engineeringNotes, migrationGuide: "Concurrent engineering edit" } }), { status: 200 });
      }
      return new Response(JSON.stringify({ error: { code: "RELEASE_REVISION_CONFLICT", message: "Revision changed" } }), { status: 409 });
    });
    const user = await openRelease();
    await user.click(screen.getByRole("button", { name: "发布说明" }));
    for (const name of ["编辑产品说明", "编辑研发说明"]) await user.click(screen.getByRole("button", { name }));
    await user.clear(screen.getByLabelText(draftLabel));
    await user.type(screen.getByLabelText(draftLabel), "Unsaved local draft");
    await user.click(screen.getByRole("button", { name: firstButton }));
    await waitFor(() => expect(payloads).toHaveLength(1));
    await waitFor(() => expect(screen.getByRole("button", { name: firstButton.replace("保存", "编辑") })).toBeEnabled());
    expect(screen.getByLabelText(draftLabel)).toHaveValue("Unsaved local draft");
    await user.click(screen.getByRole("button", { name: otherButton }));
    expect(await screen.findByText("RELEASE_REVISION_CONFLICT")).toBeInTheDocument();
    expect(payloads[1]?.[revisionKey]).toBe(revision);
    expect(screen.getByLabelText(draftLabel)).toHaveValue("Unsaved local draft");
    expect(screen.getByText("草稿已保留。重新载入当前发布单，合并后再保存，不能覆盖他人的新修订。")).toBeInTheDocument();
    await user.type(screen.getByLabelText(draftLabel), " plus manual merge");
    expect(screen.getByText("RELEASE_REVISION_CONFLICT")).toBeInTheDocument();
    expect(screen.getByLabelText(draftLabel)).toHaveValue("Unsaved local draft plus manual merge");
    expect(payloads).toHaveLength(2);
  });
});

it("confirms each documentation block through its own accessible label", async () => {
  installHTTP(release);
  const user = await openRelease();
    await user.click(screen.getByRole("button", { name: "发布说明" }));
    for (const name of ["编辑产品说明", "编辑研发说明"]) await user.click(screen.getByRole("button", { name }));
  const productConfirmation = screen.getByRole("switch", { name: /^产品确认$/ });
  const engineeringConfirmation = screen.getByRole("switch", { name: /^研发确认$/ });
  await user.click(engineeringConfirmation);
  expect(engineeringConfirmation).toBeChecked();
  expect(productConfirmation).not.toBeChecked();
  await user.click(productConfirmation);
  expect(productConfirmation).toBeChecked();
  expect(engineeringConfirmation).toBeChecked();
});

describe("release server authority and action controls", () => {
  it("leaves stable separation-of-duties rejection visible and preserves drafts", async () => {
    const stable: ProductRelease = { ...release, targetChannel: "stable", releaseStatus: "pending_final_approval" };
    const mutations: { path: string; method?: string; body: unknown }[] = [];
    installHTTP(stable, (path, options) => {
      mutations.push({ path, method: options.method, body: JSON.parse(String(options.body)) as unknown });
      return new Response(JSON.stringify({ error: { code: "RELEASE_APPROVAL_SOD_VIOLATION", message: "Actor is the release creator" } }), { status: 403 });
    });
    const user = await openRelease(stable);
    await user.clear(screen.getByLabelText("终审意见"));
    await user.type(screen.getByLabelText("终审意见"), "Local draft before final approval");
    await user.click(screen.getByRole("button", { name: "Stable 管理员终审" }));
    const confirmation = await screen.findByRole("tooltip");
    await user.click(within(confirmation).getByRole("button", { name: "OK" }));
    expect(await screen.findByText("RELEASE_APPROVAL_SOD_VIOLATION")).toBeInTheDocument();
    expect(screen.getByText("Stable 终审必须由不同于发布单创建人及任一源 QA 验收人的管理员执行。")).toBeInTheDocument();
    expect(screen.getByLabelText("终审意见")).toHaveValue("Local draft before final approval");
    expect(screen.getAllByText("待终审签发", { selector: ".vela-status-dot-label" }).length).toBeGreaterThanOrEqual(1);
    await user.type(screen.getByLabelText("终审意见"), " retained");
    expect(screen.getByText("RELEASE_APPROVAL_SOD_VIOLATION")).toBeInTheDocument();
    expect(mutations).toEqual([{ path: "/api/product-releases/release-a/publish", method: "POST", body: { expectedRevision: 31, comment: "Local draft before final approval" } }]);
    expect(screen.getByRole("button", { name: "Stable 管理员终审" })).toBeEnabled();
  });

  it.each([
    { role: "operator", productNotes: false, engineeringNotes: true, bind: false, mutate: true, policy: false },
    { role: "qa", productNotes: false, engineeringNotes: false, bind: true, mutate: true, policy: false },
    { role: "product", productNotes: true, engineeringNotes: false, bind: false, mutate: false, policy: false },
    { role: "viewer", productNotes: false, engineeringNotes: false, bind: false, mutate: false, policy: false },
    { role: "admin", productNotes: true, engineeringNotes: true, bind: true, mutate: true, policy: true },
  ])("shows independent controls for $role rather than a broad writer flag", async ({ role, productNotes, engineeringNotes, bind, mutate, policy }) => {
    const http = installHTTP(release);
    const user = await openRelease(release, { token: "authenticated", role });
    expect(screen.getByLabelText("发布标题").hasAttribute("disabled")).toBe(!productNotes);
    expect(screen.getByLabelText("迁移指南").hasAttribute("disabled")).toBe(!engineeringNotes);
    expect(screen.getByRole("button", { name: "确认发布" }).hasAttribute("disabled")).toBe(!mutate);
    await user.click(screen.getByRole("button", { name: "发布说明" }));
    expect(!!screen.queryByRole("button", { name: "编辑产品说明" })).toBe(productNotes);
    expect(!!screen.queryByRole("button", { name: "编辑研发说明" })).toBe(engineeringNotes);
    await user.click(screen.getByRole("button", { name: "选择发布包" }));
    expect(screen.getByRole("button", { name: "解除绑定" }).hasAttribute("disabled")).toBe(!bind);
    await user.click(screen.getByRole("button", { name: /产品发布单/ }));
    expect(screen.getByRole("button", { name: /新建发布单/ }).hasAttribute("disabled")).toBe(!mutate);
    await user.click(screen.getByRole("tab", { name: /通道与回滚/ }));
    await user.click(screen.getByRole("button", { name: /通道访问策略/ }));
    expect(screen.getByRole("button", { name: "添加策略" }).hasAttribute("disabled")).toBe(!policy);
    expect(screen.getByRole("button", { name: "保存访问策略" }).hasAttribute("disabled")).toBe(!policy);
    expect(http.mock.calls.every(([, options]) => !options?.method || options.method === "GET")).toBe(true);
  });

  it.each(["operator", "qa", "product", "viewer"])("does not expose stable approval to %s", async (role) => {
    const stable: ProductRelease = { ...release, targetChannel: "stable", releaseStatus: "pending_final_approval" };
    const http = installHTTP(stable);
    await openRelease(stable, { token: "authenticated", role });
    const approve = screen.getByRole("button", { name: "Stable 管理员终审" });
    expect(approve).toBeDisabled();
    await userEvent.setup().click(approve);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(http.mock.calls.every(([, options]) => !options?.method || options.method === "GET")).toBe(true);
  });

  it("exposes channel download for platform/public channels and token hint without leaking secrets", async () => {
    const http = vi.fn<typeof fetch>(async (input) => {
      const path = new URL(String(input)).pathname;
      if (path === "/api/product-releases") return new Response(JSON.stringify([release]), { status: 200 });
      if (path === "/api/products/product-a/channels") {
        return new Response(
          JSON.stringify({
            pointers: [
              { productId: product.id, target: "linux", channel: "beta", currentProductReleaseId: release.id, currentBuildId: "repackage-a", currentVersion: "2.4.0", sha256: "c".repeat(64), displayFileName: "app-2.4.0.tar.gz" },
              { productId: product.id, target: "linux", channel: "stable", currentProductReleaseId: release.id, currentBuildId: "repackage-s", currentVersion: "2.4.0", sha256: "d".repeat(64), displayFileName: "app-2.4.0-stable.tar.gz" },
            ],
            policies: [
              { channel: "beta", accessMode: "public" },
              { channel: "stable", accessMode: "token", tokenSecretRef: "secret://release/stable-token" },
            ],
          }),
          { status: 200 },
        );
      }
      if (path === "/api/secret-references") return new Response("[]", { status: 200 });
      return new Response("{}", { status: 200 });
    });
    vi.stubGlobal("fetch", http);
    const user = userEvent.setup();
    render(<ProductReleasePage products={[product]} builds={[]} auth={{ token: "viewer-token", role: "viewer" }} />);
    await user.click(await screen.findByRole("tab", { name: /通道与回滚/ }));
    expect(await screen.findByText("公开只读")).toBeInTheDocument();
    expect(screen.getByText("分发令牌")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "下载当前成品" })).toBeEnabled();
    expect(screen.getByText("需携带 X-Release-Token")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "复制下载地址" })).toBeEnabled();
    expect(within(screen.getByRole("table")).queryByText("secret://release/stable-token")).not.toBeInTheDocument();
  });
});
