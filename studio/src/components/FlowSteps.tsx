interface FlowStepsProps {
  current: number;
  labels: readonly string[];
  name: string;
}

export function FlowSteps({ current, labels, name }: FlowStepsProps) {
  return <ol className="gate-steps" aria-label={name}>
    {labels.map((label, index) => (
      <li key={label} aria-current={index === current ? "step" : undefined}>
        <span>{index < current ? "✓" : index + 1}</span>{label}
      </li>
    ))}
  </ol>;
}

export function GateSteps({ current }: { current: number }) {
  return <FlowSteps current={current} name="验收流程" labels={["核对通道", "验收结论", "确认提交"]} />;
}
