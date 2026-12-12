// The dashboard uses Studio's compact typography and Ant controls throughout.
import { useState, type ReactNode } from "react";
import { Button, Segmented, Select, Tooltip } from "antd";
import { BarChartOutlined, CheckCircleOutlined, CloseCircleOutlined, RocketOutlined } from "@ant-design/icons";
import type { BuildRecord, Product } from "../types/vela";
import { deliveryMetrics, successRate } from "./deliveryMetrics";
import "./delivery-dashboard.css";

const metrics = [
  { key: "count", label: "构建量", icon: <BarChartOutlined />, hint: "按本地创建日期统计，包含仍在排队或执行的构建" },
  { key: "rate", label: "成功率", icon: <CheckCircleOutlined />, hint: "成功次数 ÷ 成功与失败次数之和，未完成和已取消不计入" },
  { key: "failed", label: "失败", icon: <CloseCircleOutlined />, hint: "当前状态为失败的构建，不包含已取消" },
  { key: "published", label: "已发布", icon: <RocketOutlined />, hint: "期间内创建且有发布时间的构建，按构建计数" },
] as const;
type Metric = (typeof metrics)[number]["key"];
type Totals = ReturnType<typeof deliveryMetrics>["current"];

function metricValue(totals: Totals, key: Metric) {
  if (!totals.count) return null;
  return key === "rate" ? successRate(totals) : totals[key];
}

function display(totals: Totals, key: Metric) {
  const value = metricValue(totals, key);
  return value === null ? "—" : value.toLocaleString() + (key === "rate" ? "%" : "");
}

export function DeliveryTrend({ records, products, children }: {
  records: BuildRecord[]; products: Product[]; children: ReactNode;
}) {
  const [range, setRange] = useState(7);
  const [product, setProduct] = useState<string>();
  const [selected, setSelected] = useState<Metric>("count");
  const { current, previous, days } = deliveryMetrics(records, range, product);
  const label = metrics.find(item => item.key === selected)?.label;
  const peak = Math.max(1, ...days.map(day => metricValue(day, selected) || 0));
  const step = selected === "rate" ? 25 : Math.ceil(peak / 4);
  const ticks = selected === "rate" ? 4 : Math.ceil(peak / step);
  const max = ticks * step;
  const hasValues = metricValue(current, selected) !== null;
  const stacked = selected === "count";
  return (
    <div className="delivery-board">
      <section className="delivery-trend" aria-label="构建趋势">
        <header>
          <strong>构建趋势</strong>
          <Select aria-label="趋势产品" placeholder="全部产品" allowClear showSearch optionFilterProp="label"
            value={product} onChange={setProduct}
            options={products.map(item => ({ label: item.name || item.id, value: item.id }))} />
          <Segmented value={range} onChange={setRange}
            options={[{label:"7 天", value:7}, {label:"30 天", value:30}]} />
        </header>
        <div className="delivery-totals" role="group" aria-label="选择趋势指标">
          {metrics.map(({ key, label: name, icon, hint }) => (
            <Tooltip key={key} title={hint + "。上期截止到对应日期的相同时刻。"}>
              <Button type="text" aria-pressed={selected === key} onClick={() => setSelected(key)}
                className={key === "failed" && current.failed ? "has-failures" : undefined}>
                <span className="metric-label">{name}{icon}</span>
                <b>{display(current, key)}</b>
                <small>上期 {display(previous, key)}</small>
              </Button>
            </Tooltip>
          ))}
        </div>
        <div className="trend-caption">
          <span aria-live="polite">每日{label}</span>
          {stacked && <span className="trend-legend"><span>成功</span><span>失败</span><span>其他</span></span>}
          <small>按创建日</small>
        </div>
        {hasValues ? <div className="trend-chart" role="group" aria-label={"每日" + label}>
          <div className="trend-scale" aria-hidden="true">
            {Array.from({length: ticks + 1}, (_, i) => <span key={i}>{max - i * step}{selected === "rate" ? "%" : ""}</span>)}
          </div>
          <div className="delivery-bars" data-range={range}>
            {Array.from({length: ticks + 1}, (_, i) => <span className="trend-rule" key={i} style={{top: i / ticks * 100 + "%"}} />)}
            {days.map((day, i) => {
              const value = metricValue(day, selected);
              const other = day.count - day.ok - day.failed;
              const detail = day.label + " · " + label + " " + display(day, selected)
                + " · 成功 " + day.ok + " · 失败 " + day.failed + " · 其他 " + other;
              const segments = stacked ? [day.ok, day.failed, other] : [value || 0];
              return <Tooltip key={day.date.getTime()} title={detail} trigger={["hover","focus","click"]}>
                <div className="trend-day" tabIndex={0} aria-label={detail} role="img">
                  {segments.map((amount, index) => <i key={index} className={selected === "failed" || index === 1 ? "failure" : index === 2 ? "other" : ""}
                    style={{height: amount / max * 100 + "%"}} />)}
                  {value === 0 && <span className="zero-point" />}
                  <small>{range === 7 || (i % 7 === 0 && i < 28) || i === range - 1 ? day.label : ""}</small>
                </div>
              </Tooltip>;
            })}
          </div>
        </div> : <div className="delivery-empty">{current.count ? "暂无成功或失败的构建" : "近 " + range + " 天暂无构建记录"}</div>}
        <footer>Windows <b>{current.windows}</b> Linux <b>{current.linux}</b></footer>
      </section>
      {children}
    </div>
  );
}
