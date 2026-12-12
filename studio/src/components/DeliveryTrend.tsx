import { useState } from "react";
import { Segmented, Select, Tooltip } from "antd";
import type { BuildRecord, Product } from "../types/vela";

export function DeliveryTrend({ records, products }: { records: BuildRecord[]; products: Product[] }) {
  const [days, setDays] = useState(7);
  const [product, setProduct] = useState<string>();
  const now = new Date();
  const buckets = Array.from({ length: days }, (_, i) => {
    const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() - days + 1 + i);
    return { date, label: date.getMonth() + 1 + "/" + date.getDate(), ok: 0, failed: 0, other: 0 };
  });
  const byDate = new Map(buckets.map(day => [day.date.toDateString(), day]));
  const totals = { windows: 0, linux: 0, ok: 0, failed: 0, published: 0, count: 0 };
  for (const record of records) {
    if (product && record.productId !== product) continue;
    const day = byDate.get(new Date(record.createdAt || "").toDateString());
    if (!day) continue;
    totals.count++;
    if (record.target === "windows" || record.target === "linux") totals[record.target]++;
    if (record.publishedAt) totals.published++;
    if (record.status === "succeeded") { day.ok++; totals.ok++; }
    else if (record.status === "failed") { day.failed++; totals.failed++; }
    else day.other++;
  }
  const completed = totals.ok + totals.failed;
  const peak = Math.max(1, ...buckets.map(day => day.ok + day.failed + day.other));
  return (
    <section className="delivery-trend" aria-label="构建趋势">
      <header>
        <strong>构建趋势</strong>
        <Select size="small" aria-label="趋势产品" placeholder="全部产品" allowClear
          value={product} onChange={setProduct} style={{width: 144}}
          options={products.map(item => ({ label: item.name || item.id, value: item.id }))} />
        <Segmented size="small" value={days} onChange={setDays}
          options={[{label:"7 天", value:7}, {label:"30 天", value:30}]} />
      </header>
      <div className="delivery-totals">
        <span>构建 <b>{totals.count}</b></span>
        <Tooltip title="成功次数 ÷ 成功与失败次数之和"><span>成功率 <b>{completed ? Math.round(100 * totals.ok / completed) + "%" : "—"}</b></span></Tooltip>
        <span>失败 <b>{totals.failed}</b></span>
        <span>已发布 <b>{totals.published}</b></span>
      </div>
      {totals.count ? <div className="delivery-bars">
        {buckets.map((day, i) => {
          const label = day.label + " · 成功 " + day.ok + " · 失败 " + day.failed + " · 其他 " + day.other;
          return <Tooltip key={day.label} title={label}>
            <div tabIndex={0} aria-label={label}>
              <i style={{height: day.other / peak * 100 + "%"}} />
              <i style={{height: day.failed / peak * 100 + "%"}} />
              <i style={{height: day.ok / peak * 100 + "%"}} />
              <small>{days === 7 || i % 6 === 0 || i === days - 1 ? day.label : ""}</small>
            </div>
          </Tooltip>;
        })}
      </div> : <div className="delivery-empty">近 {days} 天暂无构建记录</div>}
      <footer>按创建日期 · Windows {totals.windows}　Linux {totals.linux}
        <span>成功</span><span>失败</span><span>其他</span>
      </footer>
    </section>
  );
}
