package ecommerceagent

// DetailPageOutline is the fallback page role of each screen, for tasks without
// a drawn design variation. It keeps at least two close-ups, three goals, three
// compositions and four component types in nine pages, which the rhythm checks
// require.
var DetailPageOutline = []string{
	"卖点总览｜首屏：品牌情绪双色大标题 + 完整新品站在主题台座 + 3–4 个图标卖点气泡与引线 + 底部标语（商品状态：完整新品）",
	"场景注释｜情感使用场景：与品类匹配的模特正在使用商品（母婴如宝宝双手抱奶瓶开心喝奶），全幅人物大图 + 一角大标题 + 2 个短标签（商品状态：使用中）",
	"细节放大窗｜核心细节：商品中景 + 四角圆形放大窗展示真实局部（微距），每个放大窗配图标卖点卡片（商品状态：空置，看清透明度与内部结构）",
	"图标组｜核心功能卖点：3–4 个功能图标卡（功能名 + 一句说明），商品换角度（侧面或三分之四视角）（商品状态：与上屏不同的内容物量或开合状态）",
	"场景注释｜多场景拼图：顶部大标题 + 3 宫格场景卡（如居家/外出/成长，含模特），每格配图标与短说明（商品状态：三格各不相同）",
	"双栏对照｜痛点对比：普通做法与本商品设计分栏对照，强对比色与对勾叉号图标（商品状态：功能演示，如倒置不漏、密封）",
	"细节放大窗｜结构拆解：组件拆开平铺或爆炸分层，逐个标注部件与卖点（商品状态：拆解组件）",
	"场景注释｜另一真实使用场景：换环境、景别与人物动作（如外出携带或收纳）（商品状态：收纳或携带）",
	"规格卡｜产品信息收尾：上半部情感模特大图 + 大标题，下半部产品信息卡（容量/尺寸/材质/适用人群/核心特点等逐行图标列表）+ 底部标语（商品状态：完整新品）",
}

func PlanningOutline(count int) []string {
	outline := make([]string, count)
	for i := range outline {
		switch {
		case i == 0:
			outline[i] = DetailPageOutline[0]
		case i == count-1 && count > 1:
			outline[i] = DetailPageOutline[len(DetailPageOutline)-1]
		default:
			outline[i] = DetailPageOutline[1+(i-1)%(len(DetailPageOutline)-2)]
		}
	}
	return outline
}
