import { useRef, useState } from "react";
import { Button, Checkbox, Form, Input, Radio, Typography } from "antd";
import { InlineNotice } from "./InlineNotice";
import type { AuthState, BuildQAQualification as Qualification, BuildRecord } from "../types/vela";
import { qualifyBuild, type ReleaseChannel } from "../lib/releaseApi";
import { canReleaseAction } from "../lib/releasePermissions";
import { translateError, type ErrorLike } from "../lib/i18n";
import { formatChannelLabel } from "../lib/statusLabels";

interface Props {
  build: BuildRecord;
  auth: AuthState;
  channel: ReleaseChannel;
  rejectOnly: boolean;
  onCancel: () => void;
  onSaved: (build: BuildRecord) => void | Promise<void>;
}

export function GateSteps({ current }: { current: number }) {
  return <ol className="gate-steps" aria-label="验收流程">
    {["核对通道", "验收结论", "确认提交"].map((label, index) => (
      <li key={label} aria-current={index === current ? "step" : undefined}>
        <span>{index + 1}</span>{label}
      </li>
    ))}
  </ol>;
}

export function BuildQAQualification({ build, auth, channel, rejectOnly, onSaved, onCancel }: Props) {
  const [form] = Form.useForm<Qualification & { rejectionReason?: string }>();
  const [review, setReview] = useState<Qualification>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorLike | null>(null);
  const [extra, setExtra] = useState(false);
  const currentBuildId = useRef(build.id);
  currentBuildId.current = build.id;
  const status = Form.useWatch("status", form);
  const previous = build.qaQualification;
  const approved = previous?.status === "release_eligible" ? previous.eligibleChannels || [] : [];
  const target = formatChannelLabel(channel);
  const rejection = approved.length ? "撤销资格" : "拒绝";
  const permitted = canReleaseAction(auth, "qualify") && build.kind !== "release_repackage" && build.status === "succeeded";
  const removed = approved.filter(item => !review?.eligibleChannels?.includes(item));

  async function save(values: Qualification) {
    if (busy || !permitted || (rejectOnly && values.status !== "rejected")) return;
    const id = build.id;
    setBusy(true);
    setError(null);
    try {
      const updated = await qualifyBuild(id, values);
      if (currentBuildId.current === id) await onSaved(updated);
    } catch (cause) {
      if (currentBuildId.current === id) {
        setReview(undefined);
        setError(cause as ErrorLike);
      }
    } finally {
      setBusy(false);
    }
  }

  if (!permitted) return <Typography.Text type="secondary">当前无法提交 QA 验收。</Typography.Text>;
  return <section className="gate-editor" aria-label="QA 验收">
    <GateSteps current={review ? 2 : 1} />
    <strong>{build.productId} · {build.version} · {build.target} / {target}</strong>
    {error && <InlineNotice title={translateError(error)} code={error.code} />}
    <div hidden={!!review}>
      <Form form={form} layout="vertical" size="small" disabled={busy}
        initialValues={{
          status: rejectOnly ? "rejected" : undefined,
          eligibleChannels: [...new Set([...approved, channel])],
          summary: approved.length ? previous?.summary || "" : "", rejectionReason: "", testReportUrl: previous?.testReportUrl || "", knownIssues: previous?.knownIssues || "",
        }}
        onFinishFailed={({ errorFields }) => { if (errorFields.some(field => field.name[0] === "testReportUrl")) setExtra(true); }}
        onFinish={values => {
          setError(null);
          setReview({
            status: values.status,
            eligibleChannels: values.status === "rejected" ? [] : values.eligibleChannels,
            summary: (values.status === "rejected" ? values.rejectionReason : values.summary)?.trim() || "",
            testReportUrl: values.testReportUrl || "",
            knownIssues: values.knownIssues || "",
          });
        }}>
        <Form.Item className="gate-wide" name="status" label="验收结论" rules={[{ required: true, message: "请选择验收结论" }]}>
          <Radio.Group optionType="button" buttonStyle="solid" options={[
            { value: "release_eligible", label: "通过", disabled: rejectOnly },
            { value: "rejected", label: rejection },
          ]} />
        </Form.Item>
        {status === "release_eligible" && <Form.Item className="gate-wide" label="允许通道" name="eligibleChannels"
          rules={[{ type: "array", required: true, min: 1, message: "至少选择一个发布通道" },
            { validator: (_, selected: string[]) => !selected?.length || selected.includes(channel)
              ? Promise.resolve() : Promise.reject(new Error("请勾选当前通道，或返回切换目标通道")) }]}>
          <Checkbox.Group options={["beta", "rc", "stable"].map(value => ({ value, label: formatChannelLabel(value) }))} />
        </Form.Item>}
        {status && <>
          {status === "rejected" && approved.length > 0 && <strong className="gate-wide">将撤销该构建在所有通道的验收资格。</strong>}
          <Form.Item className="gate-wide" name={status === "rejected" ? "rejectionReason" : "summary"} label={status === "rejected" ? "拒绝或撤销原因" : "测试摘要"}
            rules={status === "rejected" ? [{ required: true, whitespace: true, message: "请填写拒绝或撤销原因" }] : []}>
            <Input.TextArea rows={2} />
          </Form.Item>
          <div className="gate-wide">
            <Button size="small" type="link" aria-expanded={extra} onClick={() => setExtra(!extra)}>
              {extra ? "收起" : "补充"}测试报告和已知问题
            </Button>
          </div>
          <Form.Item hidden={!extra} name="testReportUrl" label="测试报告 URL" rules={[{ type: "url", message: "请输入有效 URL" }]}><Input /></Form.Item>
          <Form.Item hidden={!extra} name="knownIssues" label="已知问题"><Input.TextArea rows={1} /></Form.Item>
        </>}
        <div className="gate-wide build-gate-actions">
          <Button onClick={onCancel}>返回通道检查</Button>
          <Button type="primary" htmlType="submit" disabled={!status}>下一步</Button>
        </div>
      </Form>
    </div>
    {review && <>
      <dl className="gate-qa-details">
        <dt>提交结论</dt><dd>{review.status === "rejected" ? rejection : "通过"}</dd>
        {review.status === "release_eligible" && <><dt>允许通道</dt><dd>{review.eligibleChannels?.map(formatChannelLabel).join("、")}</dd></>}
        {removed.length > 0 && <><dt>将撤销</dt><dd>{removed.map(formatChannelLabel).join("、")}</dd></>}
        {review.summary && <><dt>{review.status === "rejected" ? "原因" : "测试摘要"}</dt><dd>{review.summary}</dd></>}
        {review.testReportUrl && <><dt>测试报告</dt><dd>{review.testReportUrl}</dd></>}
        {review.knownIssues && <><dt>已知问题</dt><dd>{review.knownIssues}</dd></>}
      </dl>
      <Typography.Text type="secondary">提交会更新此构建的 QA 记录，产品发布单仍需单独绑定。</Typography.Text>
      <div className="build-gate-actions">
        <Button size="small" disabled={busy} onClick={() => setReview(undefined)}>上一步</Button>
        <Button size="small" type="primary" danger={review.status === "rejected" || !!removed.length}
          loading={busy} onClick={() => void save(review)}>确认提交</Button>
      </div>
    </>}
  </section>;
}
