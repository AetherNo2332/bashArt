# `canvasbinding/emotion.go`

> 域：task · 角色：表情编辑图像合成算法（椭圆羽化/颜色增益） · 迁移判断：明确退役 · 代码量：约 131 行

## 1. 角色（承担什么）

纯图像合成算法：把生成的图按表情椭圆区域羽化混合回源图；无 IO。`CompositeEmotion(source, generated, region, face)`；`EmotionRegion/EmotionContext` 类型；`bilinear` 采样。

## 2. 业务逻辑（可验证的事实）

- ✅ 输入校验：source/generated 非 nil、region/face 有效；源宽高乘积 >32,000,000 → 报错（`emotion.go:35-43`）。
- ✅ 坐标 clamp/round：region 限制在源图内（宽高≥1）；face 只 clamp 不 round（`:44-51`）。
- ✅ 椭圆中心 `cx=face.X-region.X+face.Width/2`、`cy=face.Y-region.Y-face.Height*0.28+face.Height*1.48/2`；半径 `max(1,face.Width*1.44/2)`、`max(1,face.Height*1.48/2)`；距离 = 椭圆归一化 hypot（`:65-68`）。
- ✅ 颜色增益：只在 0.72≤d<0.96 环带采样且需 count≥32，`gains[i]=clamp(sourceSum/genSum, 0.78, 1.22)`；否则 1（`:69-92`）。
- ✅ 混合：d<1 才写；d>0.7 时 alpha=1-smoothstep((d-0.7)/0.3)；每通道 `gain=1+(gains[i]-1)*(0.42+(1-alpha)*0.58)`；`src*(1-alpha)+clamp(gen*gain,0,255)*alpha`；alpha 通道同式；d≥1 像素与源完全一致（`:93-117`）。
- ✅ `bilinear` 以像素中心采样、clamp 到边界、四邻按权重（`:118-135`）。

## 3. 连接（谁用它 / 它用什么）

上游：无（`CompositeEmotion` 在本包内无调用点，推断由旧 app/材料化流程调用；需核对）。下游：stdlib image/color/math。跨域边：纯算法应属图像领域。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：算法是线上打磨的精确参数（椭圆中心偏移、半径系数、环带、增益限幅、smoothstep、双线性），若有需求应原样保留并配黄金图测试。问题：图像合成算法放 task 的 canvasbinding 包，与任务控制面毫不相干；且未见调用点，属于被挪错域的“孤儿内核”。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/generation/imageop`（或 canvas 的图像处理子包），并补充像素级黄金样本测试；task 不保留图像算法。若确认无消费者，可直接退役（不投产出）。

## 6. 证据

`backend/internal/task/canvasbinding/emotion.go:10-135`；类型 `emotion_context.go:10-21`。
