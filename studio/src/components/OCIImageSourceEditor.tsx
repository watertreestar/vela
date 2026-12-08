import { useEffect, useRef, useState } from "react";
import { AutoComplete, Button, Descriptions, Form, Input, Radio, Select, Space, Typography } from "antd";
import { InlineNotice } from "./InlineNotice";
import { resolveComponentSource } from "../lib/api";
import { listOCIRegistries, listOCIRegistryTags, ociErrorText } from "../lib/ociApi";
import type { OCIRegistry } from "../lib/ociApi";
import type { ComponentResolutionResult, ComponentSource } from "../types/vela";
import "./oci-registry.css";

export interface OCIImageSourceEditorProps { value?: ComponentSource; version?: string; onChange?: (source: ComponentSource) => void }
export function cleanOCISource(value: ComponentSource): ComponentSource {
  return { kind: "oci-image", providerId: value.providerId, imageRepository: value.imageRepository, ...(value.digest ? { digest: value.digest } : { tag: value.tag }), platform: value.platform || "linux/amd64", deliveryMode: value.deliveryMode === "tarball" ? "tarball" : "reference" };
}
export function OCIImageSourceEditor({ value = {}, version = "", onChange }: OCIImageSourceEditorProps) {
  const source = cleanOCISource(value);
  const [registries, setRegistries] = useState<OCIRegistry[]>([]);
  const [loading, setLoading] = useState(true);
  const [registryError, setRegistryError] = useState("");
  const [tags, setTags] = useState<string[]>([]);
  const [next, setNext] = useState<string>();
  const [tagLoading, setTagLoading] = useState(false);
  const [error, setError] = useState("");
  const [resolving, setResolving] = useState(false);
  const [resolution, setResolution] = useState<ComponentResolutionResult>();
  const [digestMode, setDigestMode] = useState(Boolean(value.digest));
  const sequence = useRef(0);
  const mounted = useRef(true);
  const identity = JSON.stringify(source) + version;
  const currentIdentity = useRef(identity);
  currentIdentity.current = identity;
  const tagIdentity = `${source.providerId || ""}\u0000${source.imageRepository || ""}`;
  const currentTagIdentity = useRef(tagIdentity);
  currentTagIdentity.current = tagIdentity;
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; sequence.current += 1; }; }, []);
  async function loadRegistries() {
    setLoading(true); setRegistryError("");
    try { const page = await listOCIRegistries(); if (mounted.current) setRegistries(page.items.filter((row) => row.enabled)); }
    catch (cause) { if (mounted.current) setRegistryError(ociErrorText(cause)); }
    finally { if (mounted.current) setLoading(false); }
  }
  useEffect(() => { void loadRegistries(); }, []);
  useEffect(() => { sequence.current += 1; setResolution(undefined); setResolving(false); }, [identity]);
  useEffect(() => { setDigestMode(Boolean(value.digest)); }, [value.digest]);
  useEffect(() => { setTags([]); setNext(undefined); setError(""); setTagLoading(false); }, [source.providerId, source.imageRepository]);
  function update(patch: Partial<ComponentSource>) { sequence.current += 1; setResolution(undefined); setResolving(false); setError(""); onChange?.(cleanOCISource({ ...source, ...patch })); }
  const registry = registries.find((row) => row.id === source.providerId);
  async function loadTags(last?: string) {
    if (!registry || !source.imageRepository?.trim()) return;
    const key = currentTagIdentity.current;
    setTagLoading(true); setError("");
    try { const page = await listOCIRegistryTags(registry.id, source.imageRepository.trim(), last); if (mounted.current && key === currentTagIdentity.current) { setTags((rows) => last ? [...new Set([...rows, ...page.tags])] : page.tags); setNext(page.next); } }
    catch (cause) { if (mounted.current && key === currentTagIdentity.current) setError(ociErrorText(cause)); }
    finally { if (mounted.current && key === currentTagIdentity.current) setTagLoading(false); }
  }
  const ready = Boolean(!loading && !registryError && registry && source.imageRepository?.trim() && (digestMode ? source.digest?.trim() : source.tag?.trim()) && source.platform?.trim());
  async function resolve() {
    if (!ready) return;
    const request = ++sequence.current;
    const key = currentIdentity.current;
    setResolving(true); setError(""); setResolution(undefined);
    try { const result = await resolveComponentSource(source, version); if (mounted.current && request === sequence.current && key === currentIdentity.current) setResolution(result); }
    catch (cause) { if (mounted.current && request === sequence.current && key === currentIdentity.current) setError(ociErrorText(cause)); }
    finally { if (mounted.current && request === sequence.current && key === currentIdentity.current) setResolving(false); }
  }
  return <div className="oci-source-editor">
    {registryError && <InlineNotice title="加载 OCI 仓库失败" detail={registryError} action={<Button size="small" onClick={() => void loadRegistries()}>重试</Button>} />}
    {!loading && !registryError && registries.length === 0 && !source.providerId && <Typography.Text type="secondary">没有已启用的 OCI 仓库，请联系管理员配置。</Typography.Text>}
    {!loading && !registryError && source.providerId && !registry && <InlineNotice inline tone="warning" title="所选 OCI 仓库不存在或已停用，请重新选择。" />}
    <div className="oci-form-grid">
      <Form.Item label="OCI 仓库" required><Select aria-label="OCI 仓库" loading={loading} value={source.providerId} options={registries.map((row) => ({ value: row.id, label: `${row.name} (${row.driver})` }))} onChange={(providerId: string) => update({ providerId, imageRepository: undefined, tag: undefined, digest: undefined })} /></Form.Item>
      <Form.Item label="镜像仓库路径" required extra="填写仓库内路径，不包含主机名。"><Input aria-label="镜像仓库路径" value={source.imageRepository || ""} onChange={(event) => update({ imageRepository: event.target.value, tag: undefined, digest: undefined })} /></Form.Item>
      <Form.Item label="版本选择"><Radio.Group aria-label="OCI 版本选择" value={digestMode ? "digest" : "tag"} onChange={(event) => { const digest = event.target.value === "digest"; setDigestMode(digest); update({ digest: undefined, tag: undefined }); }} options={[{ label: "镜像标签（Tag）", value: "tag" }, { label: "镜像摘要（Digest）", value: "digest" }]} /></Form.Item>
      {digestMode ? <Form.Item label="镜像摘要（Digest）" required><Input aria-label="镜像摘要" value={source.digest || ""} onChange={(event) => update({ digest: event.target.value, tag: undefined })} /></Form.Item> : <Form.Item label="镜像标签（Tag）" required><AutoComplete aria-label="镜像标签" value={source.tag || ""} options={tags.map((tag) => ({ value: tag }))} onChange={(tag: string) => update({ tag, digest: undefined })} /><Space wrap><Button size="small" loading={tagLoading} disabled={!registry || !source.imageRepository?.trim()} onClick={() => void loadTags()}>加载标签</Button>{next && <Button size="small" disabled={tagLoading} onClick={() => void loadTags(next)}>更多标签</Button>}</Space></Form.Item>}
      <Form.Item label="镜像平台" required extra="格式：OS/Arch 或 OS/Arch/Variant（如 linux/amd64）"><Input aria-label="镜像平台" value={source.platform} onChange={(event) => update({ platform: event.target.value })} /></Form.Item>
      <Form.Item label="交付模式" required><Select aria-label="OCI 交付模式" value={source.deliveryMode} options={[{ value: "reference", label: "镜像引用" }, { value: "tarball", label: "离线归档" }]} onChange={(deliveryMode: string) => update({ deliveryMode })} /></Form.Item>
    </div>
    {error && <InlineNotice title="OCI 来源操作未完成" detail={error} onClose={() => setError("")} />}
    <Button loading={resolving} disabled={!ready} onClick={() => void resolve()}>解析 OCI 来源</Button>
    {resolution && <Descriptions size="small" column={1} bordered title="精确解析结果" items={[
      { key: "uri", label: "精确地址", children: <span className="oci-exact">{resolution.uri || "未返回"}</span> },
      { key: "digest", label: "镜像摘要（Digest）", children: <span className="oci-exact">{resolution.sourceIdentity?.imageDigest || resolution.source?.digest || "未返回"}</span> },
      { key: "sha256", label: "SHA-256", children: <span className="oci-exact">{resolution.sha256 || "未返回"}</span> },
      { key: "platform", label: "平台", children: resolution.sourceIdentity?.platform || resolution.source?.platform || "未返回" },
      { key: "identity", label: "来源身份", children: <pre className="oci-exact">{JSON.stringify(resolution.sourceIdentity || {}, null, 2)}</pre> },
    ]} />}
  </div>;
}
