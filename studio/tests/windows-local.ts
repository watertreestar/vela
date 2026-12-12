import { chromium } from "@playwright/test";
import { execFileSync } from "node:child_process";
import path from "node:path";
import fs from "node:fs";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";

const { STUDIO_URL, DEMO_DIR, PACKAGING_API_URL } = process.env;
assert(STUDIO_URL && DEMO_DIR && PACKAGING_API_URL);
const browser = await chromium.launch();
const page = await browser.newPage();
page.setDefaultTimeout(15000);
page.on("response", async r => {
  if (r.status() >= 400) console.log(r.url(), r.status(), (await r.text()).slice(0,300));
});
const button = (name: string) => page.getByRole("button", {name, exact:true});
try {
  await page.goto(STUDIO_URL+"/create");
  await page.getByText("Windows 安装包",{exact:true}).first().click();
  await button("保存并继续").click();
  await button("保存并继续").click();
  await page.getByText("必需组件还没有可解析的来源。").first().waitFor();
  const inputs = ["demo.exe", "settings.json"];
  for (const [index, name] of inputs.entries()) {
    const component = page.locator(".vela-component-editor").nth(index);
    await component.locator('input[type=file]').setInputFiles(path.join(DEMO_DIR, name));
    await component.getByText(/已关联 /).waitFor();
  }
  for (let i=0;i<3;i++) await button("保存并继续").click();
  const created = page.waitForResponse(r=>r.request().method()==="POST" && r.url().endsWith("/api/builds"));
  await button("发起候选构建").click();
  const build = await (await created).json();
  console.log(build.id,build.status);
  assert.equal(build.status,"queued");
  execFileSync("bun",["package-runner.ts"],{cwd:"../runner",stdio:"inherit",timeout:40000});
  await page.goto(STUDIO_URL+"/builds");
  const download = page.waitForEvent("download");
  await button("下载").first().click();
  const file = await download;
  const bytes = await fs.promises.readFile(await file.path());
  assert.equal(bytes.toString("ascii",0,2),"MZ");
  assert.equal(bytes.readUInt32LE(bytes.readUInt32LE(60)),0x4550);
  const hash = createHash("sha256").update(bytes).digest("hex");
  const result = await (await page.request.get(PACKAGING_API_URL + "/api/builds/" + build.id)).json();
  assert.equal(result.status, "succeeded");
  assert.equal(result.artifactSha256, hash);
  assert.equal(result.windowsSigningStatus, "skipped");
  for (const [index, name] of inputs.entries()) {
    const input: Buffer = fs.readFileSync(path.join(DEMO_DIR, name));
    assert.equal(result.buildLock.components[index].sha256, createHash("sha256").update(input).digest("hex"));
  }
  const output = path.resolve("../.artifacts/windows-local");
  fs.mkdirSync(output, {recursive:true});
  await file.saveAs(path.join(output, path.basename(file.suggestedFilename())));
  console.log(file.suggestedFilename(),bytes.length,hash);
} catch (error) {
  console.error((await page.locator("body").innerText()).slice(-650));
  throw error;
} finally {
  await browser.close();
}
