// 夹具：硬编码排版 → 触发 no-hardcoded-type。
// 字号/行高只走 `--fs-*` / `--lh-*` token 或语义类（text-body / text-label / text-caption）。
export function BadHardcodedType() {
  return (
    <div className="text-[13px] leading-[18px]">
      <span className="text-sm">hardcoded</span>
      <span style={{ fontSize: 14 }}>inline</span>
    </div>
  )
}