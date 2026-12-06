import { useEffect, useRef, useState } from "react";
import { Alert, Button, Descriptions, Form, Input, List, Popconfirm, Select, Space, Switch, Table, Tabs, Tag, Typography, message } from "antd";
import type { AuthState, BuildRecord, Product, SecretReference } from "../types/vela";
import { listSecretReferences } from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import { canReleaseAction } from "../lib/releasePermissions";
import { channelDownloadUrl, channelLatestUrl, createProductRelease, downloadChannelRelease, getProductChannels, getProductRelease, listProductReleases, patchPublishedNotes, releaseAction, rollbackChannel, saveChannelPolicies, saveEngineeringNotes, saveProductNotes, unbindReleaseBuild, type ChannelPointer, type ChannelPolicy, type EngineeringNotes, type ProductNotes, type ProductRelease, type ReleaseChannel } from "../lib/releaseApi";
import { getChannelAccessModeMeta, getDriftStatusMeta, getReleaseArtifactsMeta, getReleaseDocsMeta, getReleaseRepackageMeta, getReleaseStatusMeta } from "../lib/statusLabels";
import "./release-workspace.css";

const emptyProduct: ProductNotes = { releaseTitle: "", releaseNotesMarkdown: "", upgradeNotice: "", audience: "", changeItems: [], confirmed: false };
const emptyEngineering: EngineeringNotes = { migrationGuide: "", noMigrationRequired: false, breakingChanges: [], noBreakingChanges: false, rollbackGuide: "", minDependencies: "", baselineComponentCommits: {}, confirmed: false };
interface ProductForm extends ProductNotes { changeItemsText: string }
interface EngineeringForm extends EngineeringNotes { breakingChangesText: string; baselineText: string }

function resolveChannelAccessMode(policies: ChannelPolicy[], pointer: Pick<ChannelPointer, "channel" | "target">): ChannelPolicy["accessMode"] {
  const exact = policies.find((item) => item.channel === pointer.channel && item.target === pointer.target);
  if (exact) return exact.accessMode;
  const fallback = policies.find((item) => item.channel === pointer.channel && !item.target);
  return fallback?.accessMode || "platform";
}

function StatusTag({ meta }: { meta: { label: string; color: string } }) {
  return <Tag color={meta.color}>{meta.label}</Tag>;
}

export function ProductReleasePage({ products, builds, auth }: { products: Product[]; builds: BuildRecord[]; auth: AuthState }) {
  const [notice, holder] = message.useMessage();
  const [productId, setProductId] = useState(products[0]?.id || "");
  const [releases, setReleases] = useState<ProductRelease[]>([]);
  const [selected, setSelected] = useState<ProductRelease | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorLike | null>(null);
  const [createForm] = Form.useForm<{ version: string; targetChannel: ReleaseChannel; targetPlatforms: string[]; cloneFromReleaseId?: string }>();
  const [productForm] = Form.useForm<ProductForm>();
  const [engineeringForm] = Form.useForm<EngineeringForm>();
  const [reason, setReason] = useState("");
  const [comment, setComment] = useState("");
  const [binding, setBinding] = useState<Record<string, string>>({});
  const [channels, setChannels] = useState<ChannelPointer[]>([]);
  const [policies, setPolicies] = useState<ChannelPolicy[]>([]);
  const [references, setReferences] = useState<SecretReference[]>([]);
  const sequence = useRef(0);
  const product = products.find((item) => item.id === productId);
  const currentSelection = useRef({ productId, releaseId: selected?.id });
  currentSelection.current = { productId, releaseId: selected?.id };
  const permitted = (action: Parameters<typeof canReleaseAction>[1]) => canReleaseAction(auth, action, selected?.targetChannel);

  async function refresh() {
    const requestId = ++sequence.current;
    setBusy(true); setError(null);
    try {
      const [items, channelData] = await Promise.all([listProductReleases(productId), getProductChannels(productId)]);
      if (requestId !== sequence.current) return;
      setReleases(items); setChannels(channelData.pointers || []); setPolicies(channelData.policies || []);
    } catch (cause) { if (requestId === sequence.current) setError(cause as ErrorLike); }
    finally { if (requestId === sequence.current) setBusy(false); }
  }
  useEffect(() => { if (!productId && products[0]) setProductId(products[0].id); }, [products, productId]);
  useEffect(() => { setSelected(null); setBinding({}); createForm.resetFields(); if (productId) void refresh(); return () => { sequence.current += 1; }; }, [productId]);
  useEffect(() => { if (permitted("policy")) { let active = true; void listSecretReferences().then((items) => { if (active) setReferences(items); }).catch((cause: unknown) => { if (active) setError(cause as ErrorLike); }); return () => { active = false; }; } }, [auth.token, auth.role]);
  function loadRelease(release: ProductRelease) {
    setSelected(release); setReason(""); setComment(""); setBinding({});
    const notes = { ...emptyProduct, ...release.productNotes };
    productForm.setFieldsValue({ ...notes, changeItemsText: JSON.stringify(notes.changeItems || [], null, 2) });
    const engineering = { ...emptyEngineering, ...release.engineeringNotes };
    engineeringForm.setFieldsValue({ ...engineering, breakingChangesText: (engineering.breakingChanges || []).join("\n"), baselineText: JSON.stringify(engineering.baselineComponentCommits || {}, null, 2) });
  }
  async function mutate(operation: () => Promise<ProductRelease>, savedBlock?: "product" | "engineering", reload = false) {
    if (busy) return;
    setBusy(true); setError(null);
    const requestId = sequence.current;
    try {
      const updated = await operation();
      if (requestId !== sequence.current || currentSelection.current.productId !== updated.productId || (selected && currentSelection.current.releaseId !== selected.id)) return;
      setReleases((items) => [updated, ...items.filter((item) => item.id !== updated.id)]);
      if (reload || !selected || selected.id !== updated.id) loadRelease(updated);
      else {
        // The other form retains both its draft and its original revision. A
        // concurrent edit must conflict rather than silently acquire a fresh revision.
        setSelected({ ...updated,
          ...(savedBlock !== "product" ? { productNotes: selected.productNotes, productNotesRevision: selected.productNotesRevision } : {}),
          ...(savedBlock !== "engineering" ? { engineeringNotes: selected.engineeringNotes, engineeringNotesRevision: selected.engineeringNotesRevision } : {}),
        });
        if (savedBlock === "product") { const notes = { ...emptyProduct, ...updated.productNotes }; productForm.setFieldsValue({ ...notes, changeItemsText: JSON.stringify(notes.changeItems || [], null, 2) }); }
        if (savedBlock === "engineering") { const notes = { ...emptyEngineering, ...updated.engineeringNotes }; engineeringForm.setFieldsValue({ ...notes, breakingChangesText: (notes.breakingChanges || []).join("\n"), baselineText: JSON.stringify(notes.baselineComponentCommits || {}, null, 2) }); }
      }
      const nextChannels = await getProductChannels(updated.productId);
      if (requestId === sequence.current) { setChannels(nextChannels.pointers || []); setPolicies(nextChannels.policies || []); }
    } catch (cause) { if (requestId === sequence.current) setError(cause as ErrorLike); }
    finally { if (requestId === sequence.current) setBusy(false); }
  }
  async function copyEndpoint(text: string, label: string) {
    try {
      if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(text);
      else {
        const input = document.createElement("textarea");
        input.value = text;
        input.style.position = "fixed";
        input.style.opacity = "0";
        document.body.appendChild(input);
        input.select();
        document.execCommand?.("copy");
        input.remove();
      }
      notice.success(`已复制${label}`);
    } catch {
      notice.warning(`无法自动复制${label}，请手动复制`);
    }
  }
  async function downloadChannel(pointer: ChannelPointer) {
    if (busy) return;
    setBusy(true); setError(null);
    try {
      await downloadChannelRelease(pointer);
    } catch (cause) {
      setError(cause as ErrorLike);
    } finally {
      setBusy(false);
    }
  }
  async function saveNotes(kind: "product" | "engineering") {
    if (!selected) return;
    try {
      if (kind === "product") {
        const { changeItemsText, ...values } = await productForm.validateFields();
        const changeItems: unknown = JSON.parse(changeItemsText || "[]");
        if (!Array.isArray(changeItems) || !changeItems.every((item: unknown) => item && typeof item === "object" && "type" in item && typeof item.type === "string" && "text" in item && typeof item.text === "string")) throw new Error("变更条目必须为包含 type、text 的 JSON 数组");
        const notes: ProductNotes = { ...values, changeItems: changeItems as ProductNotes["changeItems"] };
        if (notes.confirmed && (!notes.releaseTitle.trim() || !notes.releaseNotesMarkdown.trim())) throw new Error("确认产品说明前，请填写发布标题和发布说明");
        if (selected.releaseStatus === "published") {
          if (reason.trim().length < 2) throw new Error("发布后修订必须填写 2 到 500 字的原因");
          await mutate(() => patchPublishedNotes(selected, { reason, productNotes: notes }), "product");
        } else await mutate(() => saveProductNotes(selected, notes), "product");
      } else {
        const { breakingChangesText, baselineText, ...values } = await engineeringForm.validateFields();
        const baseline: unknown = JSON.parse(baselineText || "{}");
        if (!baseline || Array.isArray(baseline) || typeof baseline !== "object" || !Object.values(baseline).every((value) => typeof value === "string")) throw new Error("组件基线必须为字符串映射 JSON");
        const notes: EngineeringNotes = { ...values, breakingChanges: breakingChangesText.split("\n").map((value) => value.trim()).filter(Boolean), baselineComponentCommits: baseline as Record<string, string> };
        if (notes.confirmed && ((!notes.migrationGuide?.trim() && !notes.noMigrationRequired) || (!(notes.breakingChanges || []).length && !notes.noBreakingChanges) || (notes.noMigrationRequired && Boolean(notes.migrationGuide?.trim())) || (notes.noBreakingChanges && Boolean(notes.breakingChanges?.length)))) throw new Error("确认研发说明前，请填写迁移 / 不兼容内容，或明确声明无需迁移 / 无不兼容变更，不能同时填写互斥内容");
        if (selected.releaseStatus === "published") {
          if (reason.trim().length < 2) throw new Error("发布后修订必须填写 2 到 500 字的原因");
          await mutate(() => patchPublishedNotes(selected, { reason, engineeringNotes: notes }), "engineering");
        } else await mutate(() => saveEngineeringNotes(selected, notes), "engineering");
      }
    } catch (cause) { if (cause instanceof Error) setError(cause as ErrorLike); }
  }
  const editable = selected && !selected.notesRepackagePending && ["open", "pending_final_approval", "published"].includes(selected.releaseStatus);
  const releaseReady = selected?.docsStatus === "approved" && selected.artifactsStatus === "ready" && selected.repackageStatus === "succeeded" && (selected.boundBuilds || []).every((item) => item.smokeVerifiedAt && item.driftStatus !== "drift_detected");
  const canBind = selected?.releaseStatus === "open" && !selected.publishedAt && !selected.notesRepackagePending && permitted("bind");
  return <div className="vela-release-workspace">
    {holder}
    <div className="vela-panel-bar vela-release-toolbar">
      <Typography.Title level={2}>产品发布单</Typography.Title>
      <Space wrap>
        <Select aria-label="发布产品" value={productId || undefined} style={{ minWidth: 180 }} options={products.map((item) => ({ value: item.id, label: item.name || item.id }))} onChange={setProductId} />
        <Button onClick={() => void refresh()} loading={busy}>刷新列表与通道</Button>
      </Space>
    </div>
    {error && <Alert type="error" showIcon message={translateError(error)} description={<Space direction="vertical"><span>{error.code}</span>{error.code === "RELEASE_REVISION_CONFLICT" && <span>草稿已保留。重新载入当前发布单，合并后再保存，不能覆盖他人的新修订。</span>}{error.code === "RELEASE_APPROVAL_SOD_VIOLATION" && <span>stable 终审必须由不同于发布单创建人及任一源 QA 验收人的管理员执行。</span>}</Space>} />}
    <Tabs items={[
      { key: "releases", label: "发布工作区", children: <>
        <div className="vela-release-panel">
          <Form form={createForm} layout="vertical" initialValues={{ targetChannel: "beta", targetPlatforms: [] }} onFinish={(values) => void mutate(() => createProductRelease({ productId, ...values }))} className="vela-release-create">
            <Form.Item name="version" label="发布版本" rules={[{ required: true }, { pattern: /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/, message: "版本格式不正确" }, { validator: (_, value: string) => value?.trim().toLowerCase() === "latest" ? Promise.reject(new Error("发布单不能使用 latest")) : Promise.resolve() }]}><Input /></Form.Item>
            <Form.Item name="targetChannel" label="目标通道" rules={[{ required: true }]}><Select options={["beta", "rc", "stable"].map((value) => ({ value }))} /></Form.Item>
            <Form.Item name="targetPlatforms" label="目标平台" rules={[{ required: true, type: "array", min: 1 }]}><Select mode="multiple" options={(product?.targets || []).map((value) => ({ value }))} /></Form.Item>
            <Form.Item name="cloneFromReleaseId" label="克隆文案自" help="只复制文本，双方需在新通道重新确认。"><Select allowClear options={releases.map((item) => ({ value: item.id, label: `${item.version} / ${item.targetChannel} / ${item.id}` }))} /></Form.Item>
            <Form.Item label=" "><Button htmlType="submit" type="primary" disabled={!productId || !permitted("create")} loading={busy}>创建发布单</Button></Form.Item>
          </Form>
        </div>
        <div className="vela-table-surface">
          <Table<ProductRelease> size="small" rowKey="id" loading={busy} dataSource={releases} scroll={{ x: 950 }} pagination={{ pageSize: 8 }} locale={{ emptyText: "此产品尚无发布单。创建发布单后，产品文案和 QA 产物可以并行准备。" }} columns={[
            { title: "版本 / 通道", key: "version", render: (_, item) => <Button type="link" disabled={busy} onClick={() => { setError(null); loadRelease(item); }}>{item.version} / {item.targetChannel}</Button> },
            { title: "文档", dataIndex: "docsStatus", render: (value: string) => <StatusTag meta={getReleaseDocsMeta(value)} /> },
            { title: "绑定", dataIndex: "artifactsStatus", render: (value: string) => <StatusTag meta={getReleaseArtifactsMeta(value)} /> },
            { title: "封包", dataIndex: "repackageStatus", render: (value: string) => <StatusTag meta={getReleaseRepackageMeta(value)} /> },
            { title: "发布", dataIndex: "releaseStatus", render: (value: string) => <StatusTag meta={getReleaseStatusMeta(value)} /> },
            { title: "创建人", dataIndex: "createdBy" },
            { title: "修订", dataIndex: "revision" },
          ]} />
        </div>
        {selected && <section className="vela-release-detail">
          <div className="vela-panel-bar">
            <Space wrap>
              <Typography.Title level={3}>{selected.version} / {selected.targetChannel}</Typography.Title>
              <StatusTag meta={getReleaseStatusMeta(selected.releaseStatus)} />
              <Typography.Text code>{selected.id}</Typography.Text>
            </Space>
            <Space wrap>
              <Button loading={busy} onClick={() => void mutate(() => getProductRelease(selected.id), undefined, true)}>重新载入当前单据</Button>
              <Button disabled={!permitted("create")} onClick={() => { createForm.setFieldsValue({ version: selected.version, targetChannel: selected.targetChannel === "beta" ? "rc" : "stable", targetPlatforms: selected.targetPlatforms, cloneFromReleaseId: selected.id }); }}>克隆到新通道</Button>
            </Space>
          </div>
          <Descriptions size="small" column={{ xs: 1, sm: 2, lg: 4 }} items={[
            { key: "docs", label: "文档", children: <StatusTag meta={getReleaseDocsMeta(selected.docsStatus)} /> },
            { key: "artifacts", label: "产物", children: <StatusTag meta={getReleaseArtifactsMeta(selected.artifactsStatus)} /> },
            { key: "repackage", label: "封包", children: <StatusTag meta={getReleaseRepackageMeta(selected.repackageStatus)} /> },
            { key: "revision", label: "动作修订", children: selected.revision },
          ]} />
          {selected.releaseStatus === "published" && <Form.Item label="本次在线文案修订原因（必填）"><Input.TextArea maxLength={500} value={reason} onChange={(event) => setReason(event.target.value)} rows={2} /></Form.Item>}
          <div className="vela-release-notes">
            <section><Typography.Title level={4}>产品说明 · r{selected.productNotesRevision}</Typography.Title><Form name="product-notes" form={productForm} layout="vertical" disabled={!editable || !permitted("productNotes") || busy} onValuesChange={(changed: Partial<ProductForm>) => { if (!("confirmed" in changed)) productForm.setFieldValue("confirmed", false); }}>
              <Form.Item name="releaseTitle" label="发布标题" rules={[{ max: 120 }]}><Input /></Form.Item>
              <Form.Item name="releaseNotesMarkdown" label="发布说明 Markdown"><Input.TextArea rows={6} maxLength={65536} /></Form.Item>
              <Form.Item name="changeItemsText" label="变更条目 JSON"><Input.TextArea rows={3} /></Form.Item>
              <Form.Item name="upgradeNotice" label="升级注意事项"><Input.TextArea rows={2} /></Form.Item>
              <Form.Item name="audience" label="面向用户"><Input /></Form.Item>
              <Form.Item name="confirmed" label="产品确认" valuePropName="checked"><Switch /></Form.Item>
              <Button type="primary" disabled={!editable || !permitted("productNotes")} loading={busy} onClick={() => void saveNotes("product")}>保存产品说明</Button>
            </Form></section>
            <section><Typography.Title level={4}>研发说明 · r{selected.engineeringNotesRevision}</Typography.Title><Form name="engineering-notes" form={engineeringForm} layout="vertical" disabled={!editable || !permitted("engineeringNotes") || busy} onValuesChange={(changed: Partial<EngineeringForm>) => { if (!("confirmed" in changed)) engineeringForm.setFieldValue("confirmed", false); }}>
              <Form.Item name="migrationGuide" label="迁移指南"><Input.TextArea rows={3} /></Form.Item><Form.Item name="noMigrationRequired" label="无需迁移" valuePropName="checked"><Switch /></Form.Item>
              <Form.Item name="breakingChangesText" label="不兼容变更（每行一项）"><Input.TextArea rows={3} /></Form.Item><Form.Item name="noBreakingChanges" label="无不兼容变更" valuePropName="checked"><Switch /></Form.Item>
              <Form.Item name="rollbackGuide" label="回滚指引"><Input.TextArea rows={2} /></Form.Item><Form.Item name="minDependencies" label="最低依赖版本"><Input /></Form.Item>
              <Form.Item name="baselineText" label="组件基线 JSON"><Input.TextArea rows={3} /></Form.Item><Form.Item name="confirmed" label="研发确认" valuePropName="checked"><Switch /></Form.Item>
              <Button type="primary" disabled={!editable || !permitted("engineeringNotes")} loading={busy} onClick={() => void saveNotes("engineering")}>保存研发说明</Button>
            </Form></section>
          </div>
          <Typography.Title level={4} className="vela-release-subtitle">目标平台与 QA 绑定</Typography.Title>
          <div className="vela-table-surface">
            <Table size="small" rowKey="target" pagination={false} scroll={{ x: 1000 }} dataSource={selected.targetPlatforms.map((target) => ({ target, bound: selected.boundBuilds?.find((item) => item.target === target) }))} columns={[
              { title: "平台", dataIndex: "target" },
              { title: "源 QA Build", key: "source", render: (_, row) => <Space direction="vertical"><span>{row.bound?.sourceQaBuildId || "未绑定"}</span><Select aria-label={`${row.target} QA 构建`} style={{ width: 240 }} value={binding[row.target]} placeholder="选择同版本已验收构建" onChange={(value) => setBinding((current) => ({ ...current, [row.target]: value }))} options={builds.filter((item) => item.productId === selected.productId && item.target === row.target && item.version === selected.version && item.kind !== "release_repackage" && item.status === "succeeded" && item.qaQualification?.status === "release_eligible" && item.qaQualification.eligibleChannels?.includes(selected.targetChannel)).map((item) => ({ value: item.id, label: item.id }))} disabled={!canBind} /></Space> },
              { title: "漂移 / 证据", key: "drift", render: (_, row) => <Space direction="vertical"><StatusTag meta={getDriftStatusMeta(row.bound?.driftStatus)} />{row.bound?.driftDiffs?.map((diff) => <span key={diff.componentId}>{diff.componentId}: {diff.fromRef || "空"} → {diff.toRef || "空"}</span>)}<Typography.Text code>{row.bound?.buildLockHash}</Typography.Text></Space> },
              { title: "封包 / 冒烟", key: "package", render: (_, row) => <Space direction="vertical"><StatusTag meta={getReleaseRepackageMeta(row.bound?.repackageStatus)} /><span>{row.bound?.repackagedBuildId}</span><span>{row.bound?.smokeVerifiedAt ? "冒烟通过" : "未验证"}</span>{row.bound?.repackageError && <Typography.Text type="danger">{row.bound.repackageError}</Typography.Text>}<Typography.Text code>{row.bound?.finalSha256}</Typography.Text></Space> },
              { title: "操作", key: "actions", render: (_, row) => <Space wrap><Button size="small" type="primary" disabled={busy || !binding[row.target] || !canBind} onClick={() => void mutate(() => releaseAction(selected, "bind-build", { buildId: binding[row.target] }))}>绑定</Button><Button size="small" disabled={busy || !row.bound || !canBind} onClick={() => void mutate(() => unbindReleaseBuild(selected, row.target))}>解绑</Button>{row.bound?.repackageStatus === "failed" && <Button size="small" disabled={busy || !permitted("repackage") || selected.releaseStatus !== "open"} onClick={() => void mutate(() => releaseAction(selected, "repackage", { targets: [row.target] }))}>重试此平台</Button>}</Space> },
            ]} />
          </div>
          <Form.Item label="漂移确认 / 终审意见"><Input.TextArea value={comment} onChange={(event) => setComment(event.target.value)} rows={2} /></Form.Item>
          {selected.targetChannel === "stable" && <Alert type="info" message="stable 需管理员终审；开启认证时，终审人不能是发布单创建人或任何源构建的 QA 验收人。界面角色不会授予服务端权限。" />}
          {selected.notesRepackagePending && <Alert type="info" message="正在以原 QA 锁重封包修订文档。旧通道指针保持生效，源 QA 绑定与文案已冻结；失败平台可局部重试，stable 完成后仍需独立终审。" />}
          <Space wrap className="vela-release-actions">
            <Button disabled={busy || !permitted("drift") || !comment.trim() || !(selected.boundBuilds || []).some((item) => item.driftStatus === "drift_detected")} onClick={() => void mutate(() => releaseAction(selected, "acknowledge-drift", { comment }))}>确认全部组件漂移</Button>
            <Button disabled={busy || !permitted("repackage") || selected.releaseStatus !== "open" || selected.docsStatus !== "approved" || selected.artifactsStatus !== "ready" || (selected.boundBuilds || []).some((item) => item.driftStatus === "drift_detected")} onClick={() => void mutate(() => releaseAction(selected, "repackage"))}>开始 / 重试未完成封包</Button>
            <Popconfirm title={selected.targetChannel === "stable" ? "确认终审并原子切换 stable 通道？" : "确认发布并切换通道？"} onConfirm={() => mutate(() => releaseAction(selected, "publish", { comment }))}><Button type="primary" disabled={busy || !permitted("publish") || !releaseReady || (selected.targetChannel === "stable" ? selected.releaseStatus !== "pending_final_approval" : !["open", "published"].includes(selected.releaseStatus))}>{selected.targetChannel === "stable" ? "stable 管理员终审" : "发布 / 刷新通道"}</Button></Popconfirm>
            <Button disabled={busy || !permitted("repackage") || selected.releaseStatus !== "published"} onClick={() => void mutate(() => releaseAction(selected, "repackage-notes"))}>以原 QA 锁重封包修订文档</Button>
            <Popconfirm title="取消发布单并释放此单据占用？" onConfirm={() => mutate(() => releaseAction(selected, "cancel"))}><Button danger disabled={busy || !permitted("cancel") || Boolean(selected.publishedAt) || selected.notesRepackagePending || !["open", "pending_final_approval"].includes(selected.releaseStatus)}>取消发布单</Button></Popconfirm>
          </Space>
          {!!selected.notesRevisions?.length && <List size="small" header="发布后文案修订历史" dataSource={selected.notesRevisions} renderItem={(item) => <List.Item>r{item.revision} · {item.reason} · {item.editedBy} · {item.editedAt}</List.Item>} />}
        </section>}
      </> },
      { key: "channels", label: "通道与回滚", children: <>
        <div className="vela-release-panel">
          <Typography.Title level={4} className="vela-release-subtitle">通道访问策略</Typography.Title>
          <Typography.Paragraph type="secondary">默认仅平台用户。分发令牌只填写 SecretRef，不保存或回显令牌值；public 将允许匿名下载公开发布信息。</Typography.Paragraph>
          {policies.map((policy, index) => <Space wrap key={index} className="vela-release-policy">
            <Select aria-label="策略通道" value={policy.channel} disabled={!permitted("policy")} options={["beta", "rc", "stable"].map((value) => ({ value }))} onChange={(channel) => setPolicies((items) => items.map((item, i) => i === index ? { ...item, channel } : item))} />
            <Select aria-label="策略平台" allowClear placeholder="所有平台" value={policy.target} disabled={!permitted("policy")} options={(product?.targets || []).map((value) => ({ value }))} onChange={(target: string | undefined) => setPolicies((items) => items.map((item, i) => i === index ? { ...item, target } : item))} />
            <Select aria-label="访问模式" value={policy.accessMode} disabled={!permitted("policy")} options={["platform", "token", "public"].map((value) => ({ value }))} onChange={(accessMode: ChannelPolicy["accessMode"]) => setPolicies((items) => items.map((item, i) => i === index ? { ...item, accessMode, tokenSecretRef: accessMode === "token" ? item.tokenSecretRef : undefined } : item))} />
            {policy.accessMode === "token" && <Select aria-label="分发令牌 SecretRef" showSearch value={policy.tokenSecretRef} style={{ minWidth: 220 }} disabled={!permitted("policy")} options={references.map((item) => ({ value: item.secretRef, label: item.name || item.secretRef }))} onChange={(tokenSecretRef) => setPolicies((items) => items.map((item, i) => i === index ? { ...item, tokenSecretRef } : item))} />}
            <Button disabled={!permitted("policy")} onClick={() => setPolicies((items) => items.filter((_, i) => i !== index))}>移除策略</Button>
          </Space>)}
          <Space wrap><Button disabled={!permitted("policy")} onClick={() => setPolicies((items) => [...items, { channel: ["beta", "rc", "stable"].find((channel) => !items.some((item) => item.channel === channel && !item.target)) || "beta", accessMode: "platform" }])}>添加策略</Button><Button type="primary" disabled={!permitted("policy") || busy || policies.some((item) => item.accessMode === "token" && !item.tokenSecretRef)} loading={busy} onClick={async () => { setBusy(true); setError(null); try { await saveChannelPolicies(productId, policies); await refresh(); } catch (cause) { setError(cause as ErrorLike); } finally { setBusy(false); } }}>保存访问策略</Button></Space>
        </div>
        <div className="vela-table-surface">
          <Table<ChannelPointer> rowKey={(item) => `${item.target}-${item.channel}`} size="small" scroll={{ x: 1020 }} dataSource={channels} pagination={false} locale={{ emptyText: "此产品尚无已发布通道指针。" }} columns={[
            { title: "平台", dataIndex: "target" },
            { title: "通道", dataIndex: "channel" },
            { title: "访问模式", key: "accessMode", render: (_, pointer) => <StatusTag meta={getChannelAccessModeMeta(resolveChannelAccessMode(policies, pointer))} /> },
            { title: "当前版本", dataIndex: "currentVersion" },
            { title: "当前封包", dataIndex: "currentBuildId" },
            { title: "SHA-256", dataIndex: "sha256", render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
            {
              title: "分发下载",
              key: "distribution",
              render: (_, pointer) => {
                const accessMode = resolveChannelAccessMode(policies, pointer);
                return (
                  <Space wrap>
                    {accessMode === "token" ? (
                      <>
                        <Button size="small" onClick={() => void copyEndpoint(channelDownloadUrl(pointer), "通道下载地址")}>复制下载地址</Button>
                        <Typography.Text type="secondary">需携带 X-Release-Token</Typography.Text>
                      </>
                    ) : (
                      <Button size="small" type="primary" disabled={busy} onClick={() => void downloadChannel(pointer)}>下载当前成品</Button>
                    )}
                    <Button size="small" onClick={() => void copyEndpoint(channelLatestUrl(pointer), "latest 元数据地址")}>复制 latest 地址</Button>
                  </Space>
                );
              },
            },
          ]} expandable={{ expandedRowRender: (pointer) => <ChannelHistory pointer={pointer} canRollback={permitted("rollback")} onChanged={refresh} onError={setError} /> }} />
        </div>
      </> },
    ]} />
  </div>;
}

function ChannelHistory({ pointer, canRollback, onChanged, onError }: { pointer: ChannelPointer; canRollback: boolean; onChanged: () => Promise<void>; onError: (error: ErrorLike) => void }) {
  const [targetBuildId, setTargetBuildId] = useState<string>();
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  return <section><List size="small" dataSource={pointer.history || []} locale={{ emptyText: "尚无可回滚的历史指针" }} renderItem={(item) => <List.Item>{item.version} · {item.buildId} · {item.action} · {item.reason || ""} · {item.actorId}</List.Item>} /><Space wrap><Select aria-label="回滚目标构建" placeholder="选择历史成品" style={{ minWidth: 250 }} options={(pointer.history || []).map((item) => ({ value: item.buildId, label: `${item.version} / ${item.buildId}` }))} value={targetBuildId} onChange={setTargetBuildId} disabled={!canRollback} /><Input aria-label="回滚原因" placeholder="回滚原因（2 到 500 字）" maxLength={500} value={reason} onChange={(event) => setReason(event.target.value)} disabled={!canRollback} /><Popconfirm title="确认回滚通道指针？不会改写任何历史文件。" onConfirm={async () => { if (!targetBuildId) return; setBusy(true); try { await rollbackChannel(pointer, targetBuildId, reason); await onChanged(); } catch (cause) { onError(cause as ErrorLike); } finally { setBusy(false); } }}><Button danger loading={busy} disabled={!canRollback || !targetBuildId || reason.trim().length < 2}>回滚通道</Button></Popconfirm></Space></section>;
}
