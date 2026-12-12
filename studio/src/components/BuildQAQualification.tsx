import { useEffect, useRef, useState } from "react";
import { Button, Form, Input, Select, Space, Tag, Typography } from "antd";
import { InlineNotice } from "./InlineNotice";
import type { AuthState, BuildQAQualification as Qualification, BuildRecord } from "../types/vela";
import { qualifyBuild } from "../lib/releaseApi";
import { canReleaseAction } from "../lib/releasePermissions";
import { translateError, type ErrorLike } from "../lib/i18n";
import { formatChannelLabel, getQAStatusMeta } from "../lib/statusLabels";

export function BuildQAQualification({ build, auth, onSaved, onCancel }: { onCancel?: () => void; build: BuildRecord; auth: AuthState; onSaved: (build: BuildRecord) => void | Promise<void> }) {
  const [form] = Form.useForm<Qualification>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorLike | null>(null);
  const currentBuildId = useRef(build.id);
  currentBuildId.current = build.id;
  useEffect(() => {
    form.setFieldsValue({ eligibleChannels: [], summary: "", testReportUrl: "", knownIssues: "", ...build.qaQualification, status: build.qaQualification?.status === "rejected" ? "rejected" : "release_eligible" });
    setError(null);
  }, [build.id, build.qaQualification, form]);
  const eligible = build.kind !== "release_repackage" && build.status === "succeeded";
  const permitted = canReleaseAction(auth, "qualify");
  async function save(values: Qualification) {
    if (busy || !eligible || !permitted) return;
    const id = build.id;
    setBusy(true); setError(null);
    try { const updated = await qualifyBuild(id, values); if (currentBuildId.current === id) await onSaved(updated); }
    catch (cause) { if (currentBuildId.current === id) setError(cause as ErrorLike); }
    finally { setBusy(false); }
  }
  const qaMeta = getQAStatusMeta(build.qaQualification?.status);
  return <section className="gate-editor">
    <Space wrap><Typography.Title level={4}>QA 资格</Typography.Title><Tag color={qaMeta.color}>{qaMeta.label}</Tag>{build.qaQualification?.verifiedBy && <Typography.Text type="secondary">验收人 {build.qaQualification.verifiedBy}</Typography.Text>}</Space>
    {!eligible && <Typography.Text type="secondary">仅成功的候选构建可以进行 QA 验收；重封包构建不能作为 QA 源。</Typography.Text>}
    {!permitted && <Typography.Text type="secondary">只有测试验收人员或管理员可以验收，交付运维人员不能代替 QA。服务端仍执行最终授权。</Typography.Text>}
    {error && <InlineNotice title={translateError(error)} code={error.code} />}
    <Form form={form} layout="vertical" size="small" disabled={!eligible || !permitted || busy} onFinish={(values) => void save(values)}>
      <Form.Item name="status" label="验收结论" rules={[{ required: true }]}><Select options={[{ value: "release_eligible", label: "具备发布资格" }, { value: "rejected", label: "拒绝 / 撤销资格" }]} /></Form.Item>
      <Form.Item noStyle shouldUpdate={(before, after) => before.status !== after.status}>{({ getFieldValue }) => <Form.Item name="eligibleChannels" label="允许通道" rules={getFieldValue("status") === "release_eligible" ? [{ required: true, type: "array", min: 1, message: "至少选择一个发布通道" }] : []}><Select mode="multiple" options={["beta", "rc", "stable"].map((value) => ({ value, label: formatChannelLabel(value) }))} /></Form.Item>}</Form.Item>
      <Form.Item noStyle shouldUpdate={(before, after) => before.status !== after.status}>{({ getFieldValue }) => <Form.Item className="gate-wide" name="summary" label="测试摘要 / 拒绝原因" rules={getFieldValue("status") === "rejected" ? [{ required: true, whitespace: true, message: "请填写拒绝原因" }] : []}><Input.TextArea rows={2} /></Form.Item>}</Form.Item>
      <Form.Item name="testReportUrl" label="测试报告 URL" rules={[{ type: "url", message: "请输入有效 URL" }]}><Input /></Form.Item>
      <Form.Item name="knownIssues" label="已知问题"><Input.TextArea rows={1} /></Form.Item>
      <div className="gate-wide build-gate-actions">
        {onCancel && <Button onClick={onCancel} disabled={busy}>取消</Button>}
        <Button type="primary" htmlType="submit" loading={busy} disabled={!eligible || !permitted}>保存 QA 资格</Button>
      </div>
    </Form>
  </section>;
}
