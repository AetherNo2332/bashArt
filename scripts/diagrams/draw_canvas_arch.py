# -*- coding: utf-8 -*-
"""canvas 架构图生成器（PIL 手绘坐标，保证模块名与依赖方向准确）。

输出：docs/build/diagrams/*.png
依据：docs/build/canvas-construction-plan-2026-12-14.md + docs/gen2/canvas2/
"""
import math
import os

from PIL import Image, ImageDraw, ImageFont

S = 2
FONT_B = r"C:\Windows\Fonts\msyhbd.ttc"
FONT_R = r"C:\Windows\Fonts\msyh.ttc"
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
OUT = os.path.join(ROOT, "docs", "build", "diagrams")

BG = "#F8FAFC"
CARD = "#FFFFFF"
INK = "#0F172A"
MUT = "#64748B"

BLUE = "#1D4ED8"
BLUE_BG = "#EFF6FF"
BLUE_BD = "#93C5FD"
PURPLE = "#6D28D9"
PURPLE_BG = "#F5F3FF"
PURPLE_BD = "#C4B5FD"
GREEN = "#047857"
GREEN_BG = "#ECFDF5"
GREEN_BD = "#6EE7B7"
AMBER = "#B45309"
AMBER_BG = "#FFFBEB"
AMBER_BD = "#FCD34D"
TEAL = "#0E7490"
TEAL_BG = "#ECFEFF"
TEAL_BD = "#67E8F9"
RED = "#B91C1C"
RED_BG = "#FEF2F2"
RED_BD = "#FCA5A5"
GRAY = "#475569"
GRAY_BG = "#F1F5F9"
GRAY_BD = "#CBD5E1"

_font_cache = {}


def font(size, bold=False):
    key = (size, bold)
    if key not in _font_cache:
        _font_cache[key] = ImageFont.truetype(FONT_B if bold else FONT_R, int(size * S))
    return _font_cache[key]


def P(v):
    return int(round(v * S))


def wrap(text, fnt, maxw_dev):
    out = []
    for seg in text.split("\n"):
        cur = ""
        for ch in seg:
            if fnt.getlength(cur + ch) <= maxw_dev:
                cur += ch
            else:
                if cur:
                    out.append(cur)
                cur = ch
        out.append(cur)
    return out


def dashed_line(d, p1, p2, color, width=2, dash=9, gap=6):
    x1, y1 = p1
    x2, y2 = p2
    length = math.hypot(x2 - x1, y2 - y1)
    if length == 0:
        return
    ux, uy = (x2 - x1) / length, (y2 - y1) / length
    pos = 0.0
    while pos < length:
        end = min(pos + dash, length)
        d.line(
            [P(x1 + ux * pos), P(y1 + uy * pos), P(x1 + ux * end), P(y1 + uy * end)],
            fill=color,
            width=P(width),
        )
        pos += dash + gap


def dashed_rect(d, box, color, width=2):
    x1, y1, x2, y2 = box
    dashed_line(d, (x1, y1), (x2, y1), color, width)
    dashed_line(d, (x2, y1), (x2, y2), color, width)
    dashed_line(d, (x2, y2), (x1, y2), color, width)
    dashed_line(d, (x1, y2), (x1, y1), color, width)


def box(d, x, y, w, h, title, lines=(), fill=CARD, border=GRAY_BD, tcolor=INK,
        bcolor=GRAY, dashed=False, tsize=15, bsize=12.5, radius=10, pad=15):
    if dashed:
        d.rounded_rectangle([P(x), P(y), P(x + w), P(y + h)], radius=P(radius), fill=fill)
        dashed_rect(d, (x + 2, y + 2, x + w - 2, y + h - 2), border, 2)
    else:
        d.rounded_rectangle(
            [P(x), P(y), P(x + w), P(y + h)],
            radius=P(radius),
            fill=fill,
            outline=border,
            width=P(1.6),
        )
    cy = y + pad * 0.85
    if title:
        tf = font(tsize, True)
        for line in wrap(title, tf, P(w - pad * 2)):
            d.text((P(x + pad), P(cy)), line, font=tf, fill=tcolor)
            cy += tsize * 1.42
        cy += 3
    if lines:
        bf = font(bsize)
        for raw in lines:
            for line in wrap(raw, bf, P(w - pad * 2)):
                d.text((P(x + pad), P(cy)), line, font=bf, fill=bcolor)
                cy += bsize * 1.52


def arrow(d, pts, color=GRAY, width=2, dashed=False, head=10):
    if len(pts) < 2:
        return
    for i in range(len(pts) - 1):
        (x1, y1), (x2, y2) = pts[i], pts[i + 1]
        if dashed:
            dashed_line(d, (x1, y1), (x2, y2), color, width)
        else:
            d.line([P(x1), P(y1), P(x2), P(y2)], fill=color, width=P(width))
    (x1, y1), (x2, y2) = pts[-2], pts[-1]
    ang = math.atan2(y2 - y1, x2 - x1)
    hx, hy = P(x2), P(y2)
    hl = P(head)
    left = (hx - hl * math.cos(ang - 0.42), hy - hl * math.sin(ang - 0.42))
    right = (hx - hl * math.cos(ang + 0.42), hy - hl * math.sin(ang + 0.42))
    d.polygon([(hx, hy), left, right], fill=color)


def label(d, x, y, s, color=MUT, size=11.5, bg=BG):
    f = font(size)
    w = f.getlength(s)
    d.rectangle([P(x) - 4, P(y) - 3, P(x) + w + 4, P(y) + size * 1.5 * S], fill=bg)
    d.text((P(x), P(y)), s, font=f, fill=color)


def badge(d, x, y, n, color=BLUE):
    d.ellipse([P(x), P(y), P(x + 17), P(y + 17)], fill=color)
    f = font(11, True)
    d.text((P(x + 5.2), P(y + 1.4)), str(n), font=f, fill="#FFFFFF")


def header(d, title, subtitle, w):
    d.text((P(56), P(38)), title, font=font(23, True), fill=INK)
    d.text((P(56), P(78)), subtitle, font=font(13), fill=MUT)
    # legend
    lx = w - 330
    d.rounded_rectangle([P(lx), P(46), P(lx + 46), P(66)], radius=P(5), fill=CARD,
                        outline=GRAY_BD, width=P(1.6))
    d.text((P(lx + 54), P(48)), "第一批（S1）", font=font(12), fill=MUT)
    d.rounded_rectangle([P(lx), P(78), P(lx + 46), P(98)], radius=P(5), fill=CARD)
    dashed_rect(d, (lx + 1, 79, lx + 45, 97), GRAY_BD, 2)
    d.text((P(lx + 54), P(80)), "后续 / 未接线", font=font(12), fill=MUT)


def footer(d, w, h, text):
    d.text((P(56), P(h - 34)), text, font=font(11), fill="#94A3B8")


def new_canvas(w, h):
    img = Image.new("RGB", (P(w), P(h)), BG)
    return img, ImageDraw.Draw(img)


# ---------------------------------------------------------------- 图 1：后端
def draw_backend():
    W, H = 1600, 1180
    img, d = new_canvas(W, H)
    header(d, "图 1 · canvas 后端模块与依赖方向",
           "modules/canvas：字段行是唯一真源，节点是装配视图；对外只有 Read / Write / Subscribe 三面", W)

    # 入口带
    box(d, 80, 140, 200, 54, "三个操作面（同级）", ("user · program · agent",), fill=GRAY_BG, border=GRAY_BD,
        tsize=12.5, bsize=10.5)
    box(d, 320, 132, 260, 70, "surface/http", ("入参校验 · 出参装配 · SSE 端点",),
        fill=TEAL_BG, border=TEAL_BD, tcolor=TEAL, tsize=14.5, bsize=11.5)
    box(d, 620, 128, 300, 78, "facade.go", ("Read / Write / Subscribe", "只别名，零逻辑"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, tsize=15, bsize=11.5)
    box(d, 960, 128, 260, 78, "module.go", ("New(deps) (*Module, error)", "域唯一构造函数"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, tsize=15, bsize=11.5)

    arrow(d, [(280, 167), (318, 167)])
    arrow(d, [(580, 167), (618, 167)], head=9)

    # 子包 DAG
    box(d, 80, 300, 300, 132, "write", ("字段级 CRUD：set / unset", "LWW 覆盖 · 幂等 · 结构 CAS",
                                       "回执 receipt + 变更集"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11.5)
    box(d, 430, 300, 270, 120, "node", ("类型 / 字段声明（唯一声明源）", "key → path · Readers / Writers", "结构字段默认不给 agent"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, bsize=11.5)
    box(d, 760, 300, 270, 100, "read", ("视图 · 历史分页", "不复用写核路径"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11.5)
    box(d, 760, 460, 270, 100, "view", ("字段行 → 节点视图", "字段版本区间"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11.5)
    box(d, 80, 470, 300, 110, "store/", ("持久适配（行级中性）", "字段行 CRUD · 单事务 · 幂等表"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=11.5)
    box(d, 1040, 300, 480, 260, "S6 批次（消费者未出现，不提前建）",
        ("slot   槽位：Kind / Label / Role / Source",
         "edge   只读投影：Source=node → 边，不落库",
         "refs   槽位 / @ / 资产 → ref1..N（唯一归一）",
         "submission   画布语义 → 泛化快照",
         "surface/agent   形状先定；批量编排在其上"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=MUT, bcolor=MUT, dashed=True, bsize=11.5)

    # facade 总线
    arrow(d, [(770, 206), (770, 272), (230, 272), (230, 298)], head=9)
    arrow(d, [(560, 272), (560, 298)], head=9)
    label(d, 600, 250, "门面注入子包")

    # 写核 DAG
    arrow(d, [(380, 362), (428, 362)], head=9)
    label(d, 388, 336, "字段声明", size=10.5)
    arrow(d, [(895, 400), (895, 458)], head=9)
    arrow(d, [(760, 510), (720, 510), (720, 440), (565, 440), (565, 422)], head=9)
    arrow(d, [(230, 432), (230, 468)], head=9)
    label(d, 244, 440, "Store 端口", size=10.5)

    # 端口与实现
    d.text((P(80), P(660)), "端口实现由 cmd/server/assembly 注入（域内不 new 实现）",
           font=font(11.5, True), fill=MUT)
    box(d, 80, 690, 300, 92, "capability/authz", ("Authorize(action, target)", "fail-closed，无 principal 即拒"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=10.5)
    box(d, 420, 690, 320, 92, "capability/eventbus", ("Publish / Subscribe / Head", "追加日志 + 单调游标"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=11)
    box(d, 780, 690, 240, 92, "foundation/sse", ("帧编码（字节布局）", "不含业务判断"),
        fill=TEAL_BG, border=TEAL_BD, tcolor=TEAL, bsize=11)
    box(d, 1060, 690, 260, 92, "foundation/submission", ("泛化快照纯值合同", "S6 与 canvas 同批"),
        fill=AMBER_BG, border=AMBER_BD, tcolor=AMBER, dashed=True, bsize=11)
    box(d, 1360, 690, 180, 92, "migrations/canvas", ("canvas_* 表", "按域前缀集中"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11)
    box(d, 1060, 810, 260, 70, "capability/task", ("独立批次 · 只认 Submission",),
        fill=AMBER_BG, border=AMBER_BD, tcolor=AMBER, dashed=True, bsize=11)

    arrow(d, [(1190, 810), (1190, 784)], head=9, dashed=True)
    arrow(d, [(1300, 688), (1300, 562)], head=9, dashed=True)
    label(d, 1308, 620, "S6 产出", size=10.5)

    # 订阅链路（右侧走线）
    arrow(d, [(580, 784), (580, 796), (1556, 796), (1556, 104), (450, 104), (450, 130)],
          color=TEAL, head=9)
    label(d, 1035, 110, "ChangeSource → SSE 帧", color=TEAL, size=10.5)

    # 规则带
    box(d, 60, 910, 1480, 220, "守卫与硬规则（S1 起零豁免，不进 baseline）",
        ("拆分按能力轴 / 失败语义 / 归属唯一（方法数只作观测）· node 零同域依赖 · store 不认识业务子包 · 改 view 只命中 view",
         "端口只收自有类型：Store / Authorizer / ChangeSink / ChangeSource / AssetResolver / ModelCatalog；外部类型进端口即失败",
         "没有 edges 表、没有 document JSON：视图每次装配，需要性能进缓存，不回写数据库",
         "写面不接受 edges；op = 一条 Command = 一次 Write.Apply；运行域字段声明 Writers=[program]",
         "实现边只有三个落点：assembly/ · surface/ · store/；业务代码 import B.New() 即失败"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11.5, pad=16)

    footer(d, W, H, "生成于 2026-12-14 · 依据 canvas-construction-plan §3 与 canvas2/01、02、05")
    img.save(os.path.join(OUT, "01-backend-modules.png"))
    return "01-backend-modules.png"


# ---------------------------------------------------------------- 图 2：前端
def draw_frontend():
    W, H = 1600, 1080
    img, d = new_canvas(W, H)
    header(d, "图 2 · canvas 前端模块与端口注入",
           "features/canvas 是一个域、一个门面；真源在 model，IO 一律端口化由 app/ 注入", W)

    # app 层
    box(d, 60, 140, 260, 330, "app/（装配层）",
        ("routes/canvas-route.tsx", "路由级懒加载", "",
         "providers/canvas-session.tsx", "注入 CanvasTransport /", "CanvasClock / ProjectionStore", "",
         "mock/canvas-fake.ts", "开发期 fake（不进生产构建）"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11)

    # features/canvas
    d.rounded_rectangle([P(360), P(132), P(940), P(620)], radius=P(12), fill="#FFFFFF",
                        outline=PURPLE_BD, width=P(1.8))
    d.text((P(378), P(142)), "features/canvas（唯一域，向外只经 index.ts）",
           font=font(13.5, True), fill=PURPLE)

    box(d, 380, 182, 250, 108, "ui/", ("画布视口 · 节点渲染", "属性面板 · 冲突条 · 工具栏"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, tsize=14, bsize=11)
    box(d, 660, 182, 250, 108, "hooks/", ("Command 构造（OpID / 基线）", "会话装配 · 手势 · 订阅生命周期"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, tsize=14, bsize=11)
    box(d, 380, 320, 250, 120, "model/", ("真源 store（规范化实体）", "selector 派生视图", "投影：视觉边"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, tsize=14, bsize=11)
    box(d, 660, 320, 250, 120, "api/", ("transport 端口实现", "http 与 fake 同形", "wire → model 映射"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, tsize=14, bsize=11)
    box(d, 380, 470, 250, 100, "messages/", ("zh-CN / en-US", "本域唯一文案落点"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, tsize=14, bsize=11)
    box(d, 660, 470, 250, 100, "index.ts", ("唯一门面：只再导出", "禁止内联实现与业务逻辑"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, tsize=14, bsize=11)

    arrow(d, [(505, 290), (505, 318)], head=9)
    label(d, 514, 296, "只向下", size=10.5)
    arrow(d, [(630, 236), (658, 236)], head=9)
    arrow(d, [(785, 290), (785, 318)], head=9)
    arrow(d, [(630, 390), (658, 390)], head=9)
    arrow(d, [(505, 440), (505, 468)], head=9)

    # 左右注入
    arrow(d, [(320, 250), (378, 250)], color=GREEN, head=9)
    label(d, 322, 224, "注入端口", color=GREEN, size=10.5)

    # 右侧基础
    box(d, 1010, 140, 300, 92, "services/api/canvas.ts", ("wire 合同 + http 门面", "信封解包 · reason 分支"),
        fill=TEAL_BG, border=TEAL_BD, tcolor=TEAL, bsize=11)
    box(d, 1010, 258, 300, 92, "services/event/", ("frame（字节）+ sse-transport", "按 revision 单调安装"),
        fill=TEAL_BG, border=TEAL_BD, tcolor=TEAL, bsize=11)
    box(d, 1010, 376, 300, 92, "src/i18n/", ("唯一运行时内核", "codegen 注册表 + 门禁"),
        fill=TEAL_BG, border=TEAL_BD, tcolor=TEAL, bsize=11)
    box(d, 1010, 494, 300, 92, "localforage", ("视觉边（手工连线）", "按账号 scope，不入库"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=11)

    arrow(d, [(910, 380), (1008, 186)], head=9)
    arrow(d, [(910, 400), (1008, 304)], head=9)
    arrow(d, [(910, 500), (1008, 422)], head=9)
    arrow(d, [(910, 530), (1008, 540)], head=9)

    # 后端
    box(d, 1360, 140, 180, 120, "canvas 后端",
        ("surface/http", "modules/canvas", "SSE + commands"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11)
    arrow(d, [(1310, 186), (1358, 186)], head=9)
    arrow(d, [(1310, 304), (1338, 304), (1338, 200), (1358, 200)], head=9, color=TEAL)

    # 三层
    box(d, 60, 660, 720, 180, "三层不互换（域内）",
        ("真源：model/store.ts —— 只由回执与订阅事件写入（服务端实体是唯一事实）",
         "视图：selectors 纯派生 —— 不写回真源，不缓存成第二份文档",
         "投影：视觉边只进 localforage —— 不进导出、不进快照、换设备不保证还原"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11.5)

    box(d, 820, 660, 720, 180, "跨域与 IO 纪律",
        ("门面边：只 import 兄弟 features/<x> 的 index.ts，用纯类型 / 纯函数 / 常量",
         "端口边：fetch · EventSource · localforage · 路由 · randomUUID 一律声明端口，由 app/ 注入",
         "禁止：features/B/ui/xxx 深层 import；capability 域之间直接 import；自建第二套事件总线"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11.5)

    box(d, 60, 880, 1480, 130, "验收信号（S3 第一刀）",
        ("创建画布 → 创建 text 节点 → 字段写入（set / unset）→ 读视图 → 收到变更事件；OpID 重放不产生第二个节点",
         "同字段两来源：后到覆盖（LWW），被覆盖方收到 superseded；结构冲突（删除-编辑 / scope 移动）被拒且有 UI 行为",
         "首屏无 i18n key 字符串；切语言不 reload 且画布未提交内容保留"),
        fill=AMBER_BG, border=AMBER_BD, tcolor=AMBER, bsize=11.5)

    footer(d, W, H, "生成于 2026-12-14 · 依据 frontend-greenfield §6/§7 与 canvas2/09")
    img.save(os.path.join(OUT, "02-frontend-modules.png"))
    return "02-frontend-modules.png"


# ---------------------------------------------------------------- 图 3：链路
def draw_flow():
    W, H = 1720, 1000
    img, d = new_canvas(W, H)
    header(d, "图 3 · 写入 / 订阅链路与并发语义",
           "一条字段写入从 UI 到 SSE 再回到 UI；同字段按 LWW 覆盖，结构操作仍走 CAS", W)

    box(d, 60, 150, 290, 150, "① 前端 ui / hooks",
        ("Command{ surface: user,", "  opId, baseRevision,", "  fieldWrites[{path, op, value}] }", "同形状也来自 program / agent"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, bsize=10.5)
    box(d, 400, 150, 240, 150, "② surface/http",
        ("声明校验：path ∈ 字段表", "Surface ∈ Writers", "运行域只 program 可写", "edges 出现即报错"),
        fill=TEAL_BG, border=TEAL_BD, tcolor=TEAL, bsize=10.5)
    box(d, 690, 150, 330, 150, "③ write",
        ("幂等：op_id + body_hash", "LWW：同字段后到覆盖", "结构 CAS：删除-编辑 /", "scope 移动 / 指针"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11)
    box(d, 1070, 150, 300, 150, "④ store 事务",
        ("canvas_fields 写字段行", "canvas_nodes.version++", "canvas_commands 记回执"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=11)
    box(d, 1420, 150, 250, 150, "⑤ eventbus",
        ("追加日志 + 单调游标", "Publish → Subscribe"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=11)

    arrow(d, [(350, 225), (398, 225)], head=9)
    arrow(d, [(640, 225), (688, 225)], head=9)
    arrow(d, [(1020, 225), (1068, 225)], head=9)
    arrow(d, [(1370, 225), (1418, 225)], head=9)

    box(d, 690, 380, 330, 140, "拒绝（不落库）",
        ("operation_id_reused：同 op 体不同", "invalid_command：运行域 / edges", "entity_deleted：写入已删节点"),
        fill=RED_BG, border=RED_BD, tcolor=RED, bcolor=RED, dashed=True, bsize=11)
    arrow(d, [(855, 302), (855, 378)], color=RED, dashed=True, head=9)
    label(d, 866, 330, "命中即拒", color=RED, size=10.5)

    box(d, 1070, 380, 600, 140, "⑥ SSE → 前端安装",
        ("按 revision 单调安装：同 key 后到覆盖，不拼接、不合并",
         "superseded → 冲突条（以服务端为准 / 草稿重试 / 导出草稿）",
         "零事件 ≠ 已追平（核对 Head）；断线用 after=cursor"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, bsize=11)
    arrow(d, [(1545, 302), (1545, 378)], head=9)

    # 提交链路
    d.rounded_rectangle([P(56), P(560), P(1680), P(760)], radius=P(12), fill="#FFFFFF",
                        outline=AMBER_BD, width=P(1.8))
    d.text((P(76), P(574)), "提交链路：画布语义到此为止（ref1..N），task 不认识 node / slot / edge",
           font=font(13.5, True), fill=AMBER)

    box(d, 80, 612, 300, 110, "canvas submission", ("内容 + 设定 + ref1..N", "失败语义在创建 task 之前"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11)
    box(d, 420, 612, 360, 110, "foundation/submission", ("泛化纯值合同", "Kind · Content · Settings(有序)", "Refs · Fingerprint"),
        fill=AMBER_BG, border=AMBER_BD, tcolor=AMBER, bsize=10.5)
    box(d, 820, 612, 320, 110, "task（控制面）", ("身份 · 租约 · 状态机 · 幂等", "结果路由 · 计费退款"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=10.5)
    box(d, 1180, 612, 280, 110, "generation", ("能力硬校验（数量/时长/比例）", "→ provider payload"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=10.5)
    box(d, 1490, 612, 170, 110, "provider", ("上游调用",),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=10.5)

    arrow(d, [(380, 667), (418, 667)], head=9)
    arrow(d, [(780, 667), (818, 667)], head=9)
    arrow(d, [(1140, 667), (1178, 667)], head=9)
    arrow(d, [(1460, 667), (1488, 667)], head=9)

    # 规则带
    box(d, 60, 800, 1600, 160, "四条并发规则（写死在合同里，避免反复讨论）",
        ("① 定序权威：服务端画布 revision 单调，客户端不得用本地时间戳排序  ② BaseVersion 降为观测值：只做本地未确认保护，不再拒绝写入",
         "③ conflicts[] 只剩两类：superseded（被覆盖，事后通知）与结构冲突（删除-编辑 / scope 移动 / 指针 CAS）",
         "④ 不做 OT/CRDT、不逐字符合并、不做光标 presence；两人同改同一段文本会丢一方输入——这是 LWW 的固有代价"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11.5)

    footer(d, W, H, "生成于 2026-12-14 · 依据 canvas-construction-plan §5.1–§5.6 与 canvas2/05 §1.1")
    img.save(os.path.join(OUT, "03-write-subscribe-flow.png"))
    return "03-write-subscribe-flow.png"


# ---------------------------------------------------------------- 图 4：数据
def draw_data():
    W, H = 1600, 1020
    img, d = new_canvas(W, H)
    header(d, "图 4 · 字段三层、槽位统一与 refs 归一",
           "编辑层只存意图，快照层只存事实；连线是投影，不是第四种来源", W)

    box(d, 60, 140, 320, 110, "结构字段", ("type · 几何 · scopeId · locked", "默认 user / program，不进 agent 面"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=10.5)
    box(d, 400, 140, 320, 110, "内容字段", ("prompt（草稿）· content · count",),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11)
    box(d, 740, 140, 320, 110, "设定字段 settings.*", ("model · ratio · size · duration · seed",),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11)
    box(d, 1080, 140, 460, 110, "编辑层（canvas，可写）",
        ("意图：参考哪个节点 / 用哪个资产的哪个版本 / prompt / ratio", "不存解析结果，不存这一次实际用了哪张图"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11)

    box(d, 60, 300, 1000, 80, "node：字段声明（唯一声明源）· key → path 映射 · Readers / Writers 面归属 · 静态枚举校验",
        ("prompt → content.prompt    ratio → settings.ratio    x → geometry.x    references → slots",),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, bsize=10.5)
    arrow(d, [(220, 250), (220, 298)], head=9)
    arrow(d, [(560, 250), (560, 298)], head=9)
    arrow(d, [(900, 250), (900, 298)], head=9)

    # slot
    box(d, 60, 430, 480, 150, "slot：统一槽位模型",
        ("Slot{ Kind, Label, Role, Source }", "Source：node | asset(+AssetVersion) | literal | empty", "槽位不带生成参数；参数只在节点上"),
        fill=BLUE_BG, border=BLUE_BD, tcolor=BLUE, bsize=11)
    box(d, 580, 430, 300, 150, "三个入口（不是三套机制）",
        ("连线：写入时物化成 Source=node", "@mention：槽位别名（写入即解析）", "资产绑定：asset + 版本钉住"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=10.5)
    box(d, 920, 430, 300, 150, "edge：只读投影",
        ("Source=node → M → N", "不落库、不参与事务、无边表", "手工视觉边只在前端 localforage"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=10.5)
    arrow(d, [(580, 512), (542, 512)], head=9)
    label(d, 556, 486, "写入", size=10.5)
    arrow(d, [(400, 430), (400, 410), (1070, 410), (1070, 428)], head=9, dashed=True)
    label(d, 700, 392, "Source=node → 投影（反向不成立）", size=10.5)

    arrow(d, [(300, 580), (300, 618)], head=9)

    # refs
    box(d, 60, 620, 520, 160, "refs：唯一归一模块（画布语义最后一站）",
        ("ref1..N：连续、单调、全序（roleRank, label, kind, sourceKey, version）",
         "@Label → [Label]；去重键 (Kind, 来源身份, Role)",
         "失败语义在创建 task 之前：stale_binding / invalid_reference"),
        fill=PURPLE_BG, border=PURPLE_BD, tcolor=PURPLE, bsize=11)
    box(d, 620, 620, 360, 160, "快照层（task 持有）",
        ("冻结 settings + 实际 media（asset + version）", "冻结 prompt + fingerprint", "只进任务详情，不回写画布"),
        fill=AMBER_BG, border=AMBER_BD, tcolor=AMBER, bsize=10.5)
    arrow(d, [(580, 700), (618, 700)], head=9)

    box(d, 60, 830, 520, 130, "运行态回写（program 写，人和 Agent 只读）",
        ("outputs[] append 永远允许；currentOutputId 改指向要带 BaseVersion，不一致只追加",
         "写路径与人工同一条：Write.Apply(Surface=program)，没有第二条通道",
         "status / progress / error / lastTaskId 在声明中 Writers=[program]，写请求出现即拒"),
        fill=GREEN_BG, border=GREEN_BD, tcolor=GREEN, bsize=10.5)
    box(d, 620, 830, 360, 130, "foundation/submission",
        ("泛化纯值合同：Kind · OwnerScope", "Content · Settings(有序) · Refs · Fingerprint"),
        fill=AMBER_BG, border=AMBER_BD, tcolor=AMBER, bsize=10.5)
    arrow(d, [(800, 780), (800, 828)], head=9)
    label(d, 810, 794, "提交时物化", size=10.5)

    box(d, 1020, 620, 520, 340, "三条不变量（破了就是两份真相）",
        ("1  编辑层只存指向与意图，不存解析结果", "", "2  快照不回写画布：不在画布留只读影子字段，", "   也不成为下一次提交的默认值", "",
         "3  同名不同层是两份数据：画布 ratio 是「我现在选的」，", "   快照 ratio 是「那次提交用的」；互不追溯", "",
         "另外：槽位不支持「按参考图调参」，参数只在节点上；", "将来要按图粒度控制，用具名字段扩展（如 slot.influence），", "不引入通用覆盖表"),
        fill=GRAY_BG, border=GRAY_BD, tcolor=GRAY, bsize=11)

    footer(d, W, H, "生成于 2026-12-14 · 依据 canvas2/02、03、04、07")
    img.save(os.path.join(OUT, "04-data-and-refs.png"))
    return "04-data-and-refs.png"


def main():
    os.makedirs(OUT, exist_ok=True)
    outs = [draw_backend(), draw_frontend(), draw_flow(), draw_data()]
    print("\n".join(os.path.join(OUT, o) for o in outs))


if __name__ == "__main__":
    main()