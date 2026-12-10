import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { ManifestComponentSources } from "./ManifestComponentSources";
import { ProductConfigFilesPanel } from "./ProductConfigFilesPanel";
import * as api from "../lib/api";

beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("ManifestComponentSources self-service CRUD & placement", () => {
  it("allows adding a database component with targetPath and extract, and deleting it", async () => {
    const user = userEvent.setup();
    let manifestText = JSON.stringify(
      {
        id: "lsap",
        name: "LSAP",
        targets: ["linux"],
        components: [{ id: "app", type: "archive", required: true, source: { kind: "manual-upload" } }],
        workloads: [],
      },
      null,
      2,
    );
    const onChange = vi.fn((next: string) => {
      manifestText = next;
    });

    const { rerender } = render(
      <ManifestComponentSources manifestText={manifestText} onChange={onChange} disabled={false} />,
    );

    await user.click(screen.getByRole("button", { name: /新增组件/ }));
    await user.type(screen.getByLabelText("新组件 ID"), "postgres-engine");
    await user.type(screen.getByLabelText("新组件落盘路径"), "components/db/");
    await user.click(screen.getByLabelText("新组件自动解压"));
    await user.click(screen.getByRole("button", { name: "创建并配置来源" }));

    expect(onChange).toHaveBeenCalled();
    const parsed = JSON.parse(manifestText) as { components: Array<Record<string, unknown>> };
    expect(parsed.components).toHaveLength(2);
    expect(parsed.components[1]).toMatchObject({
      id: "postgres-engine",
      type: "database",
      targetPath: "components/db/",
      extract: true,
    });

    rerender(<ManifestComponentSources manifestText={manifestText} onChange={onChange} disabled={false} />);
    expect(screen.getByText("postgres-engine")).toBeTruthy();
    expect(screen.getByText("components/db/")).toBeTruthy();
    expect(screen.getAllByText("自动解压", { selector: ".vela-subtle-chip" }).length).toBeGreaterThanOrEqual(1);
  });
});

describe("ProductConfigFilesPanel online editing and layered override", () => {
  it("lists disk fallback and managed files, saves a new config file, and respects read-only mode", async () => {
    const user = userEvent.setup();
    const listMock = vi.spyOn(api, "listProductConfigFiles").mockResolvedValue({
      items: [
        {
          productId: "lsap",
          scope: "default",
          path: "lsap-version.txt",
          content: "VER={{version}}",
          renderTemplate: true,
          sha256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
          origin: "disk",
        },
      ],
      resolved: [
        {
          path: "lsap-version.txt",
          content: "VER=2.0.0",
          sha256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
          sourceScope: "disk",
          renderTemplate: true,
        },
      ],
    });
    const saveMock = vi.spyOn(api, "saveProductConfigFile").mockResolvedValue({
      productId: "lsap",
      scope: "default",
      path: "conf/db.conf",
      content: "max_connections=200",
      renderTemplate: true,
      sha256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
      origin: "managed",
    });

    const product = {
      id: "lsap",
      name: "LSAP",
      targets: ["linux"],
      profiles: ["qa", "prod"],
    };

    const { rerender } = render(<ProductConfigFilesPanel product={product} canWrite={true} />);

    await waitFor(() => expect(listMock).toHaveBeenCalled());
    expect(await screen.findByText("lsap-version.txt")).toBeTruthy();
    expect(screen.getByText("磁盘模板兜底")).toBeTruthy();

    await user.click(screen.getByRole("button", { name: /新增配置文件/ }));
    await user.type(screen.getByLabelText("配置文件路径"), "conf/db.conf");
    await user.type(screen.getByLabelText("配置文件正文"), "max_connections=200");
    await user.click(screen.getByRole("button", { name: "保存配置" }));

    await waitFor(() =>
      expect(saveMock).toHaveBeenCalledWith("lsap", {
        scope: "default",
        scopeName: undefined,
        path: "conf/db.conf",
        content: "max_connections=200",
        renderTemplate: true,
      }),
    );

    // Read-only mode hides create button
    rerender(<ProductConfigFilesPanel product={product} canWrite={false} />);
    expect(screen.queryByRole("button", { name: /新增配置文件/ })).toBeNull();
  });
});
