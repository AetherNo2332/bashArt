package generation

// 模型驱动选项的单一目录：字段名、任务键、类型、适用模式、渲染控件与校验约束都只在这里
// 声明一次。路由匹配（IsCapabilityOptionFor / IsProviderCapabilityOption）与画布生成合同
// 产物（canvas/contract 的 GENERATION_OPTION_FIELDS）都从这里派生，不再各自手写白名单。
//
// 这里只描述“用户能选的参数”，不描述渠道能力配置的值域：质量档、分辨率、比例等候选值由
// ModelCapabilityConfig 声明，因此对应条目的 Values 留空，避免把某个渠道的枚举冻结成全局事实。
// 文件末尾另有少量协议固定值域（OpenAI 音色/格式、豆包音色表与格式、语速窗口），它们不随渠道
// 配置变化，跟生成合同一起导出给前端。

// CapabilityOptionControl 是选项字段的渲染提示。它只表达“该值应该用什么控件呈现”，
// 不参与路由匹配：路由只关心某个能力维度是否声明了该选项。
type CapabilityOptionControl string

const (
	// OptionControlSelect 表示从渠道能力声明的封闭枚举中选择（quality / imageResolution / audioFormat / resolution）。
	OptionControlSelect CapabilityOptionControl = "select"
	// OptionControlText 表示自由文本输入，没有候选也没有专用控件。
	OptionControlText CapabilityOptionControl = "text"
	// OptionControlTextWithOptions 表示候选可选的自由输入（音色：非豆包渠道允许填任意 ID）。
	OptionControlTextWithOptions CapabilityOptionControl = "text-with-options"
	// OptionControlTextarea 表示多行文本（声音指令）。
	OptionControlTextarea CapabilityOptionControl = "textarea"
	// OptionControlNumber 表示数值输入（时长、数量、语速）。
	OptionControlNumber CapabilityOptionControl = "number"
	// OptionControlSwitch 表示布尔开关（生成音频、水印、透明背景）。
	OptionControlSwitch CapabilityOptionControl = "switch"
	// OptionControlSizePicker 表示图片尺寸专用控件：比例与分辨率档两个维度。
	OptionControlSizePicker CapabilityOptionControl = "size-picker"
	// OptionControlParameters 表示图片参数袋，由参数声明动态生成控件。
	OptionControlParameters CapabilityOptionControl = "parameters"
	// OptionControlHidden 表示不可由用户直接选择的维度（计费档位等），只参与路由与计价。
	OptionControlHidden CapabilityOptionControl = "hidden"
)

// CapabilityOptionConstraint 是选项的校验约束。
//
// Values 只填写真正封闭且全局一致的枚举；渠道能力声明的值域不写在这里。
// Min/Max/Step 描述数值窗口（字符串编码的数值字段同样适用，例如 audioSpeed）。
// AllowEmpty 表示空串是合法取值：只有 audioVoice 例外，空串表示走渠道默认音色。
type CapabilityOptionConstraint struct {
	Values     []any    `json:"values,omitempty"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	Step       *float64 `json:"step,omitempty"`
	AllowEmpty bool     `json:"allowEmpty"`
}

// CapabilityOption 是目录中的一条选项。
//
// ContractField 表示该选项进入画布生成合同（generationSettings.options）。目录里有两类非合同
// 字段：fpsBand 是视频处理模型的计费档位，只由服务端写入配置参与计价，永远不是用户选项；
// count 是画布拆单数，由节点 metadata.count 承载（画布按它拆出多个独立 task），同样不是
// 模型能力选项。两者都保留在目录里，因为路由匹配与参数袋默认值回填依赖它们。
type CapabilityOption struct {
	Name          string
	Task          string
	Kind          string
	Modes         []string
	Control       CapabilityOptionControl
	Constraint    CapabilityOptionConstraint
	ContractField bool
}

func catalogNumber(value float64) *float64 { return &value }

// capabilityOptions 是唯一目录。新增模型驱动选项只改这里，并在 canvas/contract 的 Options
// 上补同名 json 键；两侧一致性由 contract 包的目录一致性用例守住。
var capabilityOptions = []CapabilityOption{
	{Name: "size", Task: "size", Kind: "string", Modes: []string{"image", "video"}, Control: OptionControlSizePicker, ContractField: true},
	{Name: "imageResolution", Task: "imageResolution", Kind: "string", Modes: []string{"image"}, Control: OptionControlSelect, ContractField: true},
	{Name: "imageParameters", Task: "imageParameters", Kind: "string", Modes: []string{"image"}, Control: OptionControlParameters, ContractField: true},
	{Name: "quality", Task: "quality", Kind: "string", Modes: []string{"image"}, Control: OptionControlSelect, ContractField: true},
	// count 是画布拆单数（发 N 个独立任务，每个任务 count=1），不是模型能力：它留在目录里
	// 只为让 IsCapabilityOptionFor("image", "count") 继续成立——创作平台的参数校验与
	// ApplyChannelCapabilityDefaults 的参数袋默认值回填都读它，删掉会让带 count 的请求硬失败。
	// 它不进生成合同产物（与 fpsBand 同构：fpsBand 是计费档位不可选，count 是画布行为不进合同）。
	{Name: "count", Task: "count", Kind: "number", Modes: []string{"image"}, Control: OptionControlNumber, Constraint: CapabilityOptionConstraint{Min: catalogNumber(1), Max: catalogNumber(100), Step: catalogNumber(1)}, ContractField: false},
	{Name: "transparentBackground", Task: "transparentBackground", Kind: "boolean", Modes: []string{"image"}, Control: OptionControlSwitch, ContractField: true},
	{Name: "durationSeconds", Task: "videoSeconds", Kind: "number", Modes: []string{"video"}, Control: OptionControlNumber, Constraint: CapabilityOptionConstraint{Min: catalogNumber(0), Max: catalogNumber(86400), Step: catalogNumber(1)}, ContractField: true},
	{Name: "resolution", Task: "vquality", Kind: "string", Modes: []string{"video"}, Control: OptionControlSelect, ContractField: true},
	{Name: "generateAudio", Task: "videoGenerateAudio", Kind: "boolean", Modes: []string{"video"}, Control: OptionControlSwitch, ContractField: true},
	{Name: "watermark", Task: "videoWatermark", Kind: "boolean", Modes: []string{"video"}, Control: OptionControlSwitch, ContractField: true},
	{Name: "audioVoice", Task: "audioVoice", Kind: "string", Modes: []string{"audio"}, Control: OptionControlTextWithOptions, Constraint: CapabilityOptionConstraint{AllowEmpty: true}, ContractField: true},
	{Name: "audioFormat", Task: "audioFormat", Kind: "string", Modes: []string{"audio"}, Control: OptionControlSelect, ContractField: true},
	{Name: "audioSpeed", Task: "audioSpeed", Kind: "string", Modes: []string{"audio"}, Control: OptionControlNumber, Constraint: CapabilityOptionConstraint{Min: catalogNumber(0.25), Max: catalogNumber(4), Step: catalogNumber(0.05)}, ContractField: true},
	{Name: "audioInstructions", Task: "audioInstructions", Kind: "string", Modes: []string{"audio"}, Control: OptionControlTextarea, ContractField: true},
	// fpsBand 是火山 MediaKit 的帧率计费档（le30/le60/le120），由服务端按源视频写入，
	// 用户不可选；保留在目录里是为了让 IsCapabilityOptionFor("video", "fpsBand") 仍然成立。
	{Name: "fpsBand", Task: "fpsBand", Kind: "string", Modes: []string{"video"}, Control: OptionControlHidden, ContractField: false},
}

// CapabilityOptions 返回目录的副本，供产物生成与测试读取。
func CapabilityOptions() []CapabilityOption {
	return append([]CapabilityOption(nil), capabilityOptions...)
}

// CapabilityOptionControls 按固定顺序返回全部控件取值，供产物声明联合类型。
func CapabilityOptionControls() []CapabilityOptionControl {
	return []CapabilityOptionControl{
		OptionControlSelect, OptionControlText, OptionControlTextWithOptions, OptionControlTextarea,
		OptionControlNumber, OptionControlSwitch, OptionControlSizePicker, OptionControlParameters, OptionControlHidden,
	}
}

// CapabilityOptionFor 按 JSON 字段名查找目录条目。
func CapabilityOptionFor(name string) (CapabilityOption, bool) {
	for _, option := range capabilityOptions {
		if option.Name == name {
			return option, true
		}
	}
	return CapabilityOption{}, false
}

// capabilityOptionAppliesTo 判断条目是否适用于指定能力维度。
func capabilityOptionAppliesTo(option CapabilityOption, capability string) bool {
	normalized := NormalizeCapabilityValue(capability)
	for _, mode := range option.Modes {
		if mode == normalized {
			return true
		}
	}
	return false
}

// 渠道静态值域：这些是协议实现固定使用的候选值，不是渠道能力配置（ModelCapabilityConfig）。
// 它们与画布生成合同一起由 go generate 导出到前端，避免前端另抄一份音色/格式映射表。
type DoubaoAudioVoice struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Scene    string `json:"scene"`
	Language string `json:"language"`
}

// AudioSpeedLimitsSpec 描述语速输入控件的窗口；default 是空值与非数值时的回落值。
type AudioSpeedLimitsSpec struct {
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Step    float64 `json:"step"`
	Default float64 `json:"default"`
}

var (
	openAIAudioVoiceIDs     = []string{"alloy", "ash", "ballad", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer", "verse", "marin", "cedar"}
	openAIAudioFormatValues = []string{"mp3", "wav", "opus", "aac", "flac", "pcm"}
	doubaoAudioFormatValues = []string{"mp3", "wav", "ogg_opus", "pcm"}
	doubaoDefaultAudioVoice = "zh_female_shuangkuaisisi_moon_bigtts"
	audioSpeedLimitsSpec    = AudioSpeedLimitsSpec{Min: 0.25, Max: 4, Step: 0.05, Default: 1}
	// doubaoAudioVoices 源自火山《音色列表》的豆包语音合成模型 1.0（seed-audio-1.0 对应 seed-tts-1.0），
	// 同一个音色编号按语种重复出现时按记录保留，下拉框显示名与分组都从这里派生。
	doubaoAudioVoices = []DoubaoAudioVoice{
		{Value: "zh_male_lengkugege_emo_v2_mars_bigtts", Label: "冷酷哥哥", Scene: "多情感", Language: "中文"},
		{Value: "zh_female_tianxinxiaomei_emo_v2_mars_bigtts", Label: "甜心小美", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_guangzhoudege_emo_mars_bigtts", Label: "广州德哥", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_jingqiangkanye_emo_mars_bigtts", Label: "京腔侃爷", Scene: "多情感", Language: "中文"},
		{Value: "zh_female_linjuayi_emo_v2_mars_bigtts", Label: "邻居阿姨", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_yourougongzi_emo_v2_mars_bigtts", Label: "优柔公子", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_ruyayichen_emo_v2_mars_bigtts", Label: "儒雅男友", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_junlangnanyou_emo_v2_mars_bigtts", Label: "俊朗男友", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_beijingxiaoye_emo_v2_mars_bigtts", Label: "北京小爷", Scene: "多情感", Language: "中文"},
		{Value: "zh_female_roumeinvyou_emo_v2_mars_bigtts", Label: "柔美女友", Scene: "多情感", Language: "中文"},
		{Value: "zh_male_yangguangqingnian_emo_v2_mars_bigtts", Label: "阳光青年", Scene: "多情感", Language: "中文"},
		{Value: "zh_female_meilinvyou_emo_v2_mars_bigtts", Label: "魅力女友", Scene: "多情感", Language: "中文"},
		{Value: "zh_female_shuangkuaisisi_emo_v2_mars_bigtts", Label: "爽快思思", Scene: "多情感", Language: "中文、英式英语"},
		{Value: "zh_male_shenyeboke_emo_v2_mars_bigtts", Label: "深夜播客", Scene: "多情感", Language: "中文"},
		{Value: "en_female_candice_emo_v2_mars_bigtts", Label: "美式英语 · 坎迪丝", Scene: "多情感", Language: "美式英语"},
		{Value: "zh_female_yingyujiaoyu_mars_bigtts", Label: "蒂娜老师", Scene: "教育场景", Language: "中文、英式英语"},
		{Value: "zh_female_qinqienvsheng_moon_bigtts", Label: "亲切女声", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_qingyiyuxuan_mars_bigtts", Label: "阳光阿辰", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_xudong_conversation_wvae_bigtts", Label: "快乐小东", Scene: "通用场景", Language: "中文、美式英语"},
		{Value: "en_male_jason_conversation_wvae_bigtts", Label: "开朗学长", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_tianmeitaozi_mars_bigtts", Label: "甜美桃子", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_qingxinnvsheng_mars_bigtts", Label: "清新女声", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_zhixingnvsheng_mars_bigtts", Label: "知性女声", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_qingshuangnanda_mars_bigtts", Label: "清爽男大", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_linjianvhai_moon_bigtts", Label: "邻家女孩", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_yuanboxiaoshu_moon_bigtts", Label: "渊博小叔", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_yangguangqingnian_moon_bigtts", Label: "阳光青年", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_tianmeixiaoyuan_moon_bigtts", Label: "甜美小源", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_qingchezizi_moon_bigtts", Label: "清澈梓梓", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_jieshuoxiaoming_moon_bigtts", Label: "解说小明", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_kailangjiejie_moon_bigtts", Label: "开朗姐姐", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_linjiananhai_moon_bigtts", Label: "邻家男孩", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_tianmeiyueyue_moon_bigtts", Label: "甜美悦悦", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_xinlingjitang_moon_bigtts", Label: "心灵鸡汤", Scene: "通用场景", Language: "中文"},
		{Value: "zh_male_wenrouxiaoge_mars_bigtts", Label: "温柔小哥", Scene: "通用场景", Language: "中文"},
		{Value: "zh_female_cancan_mars_bigtts", Label: "灿灿", Scene: "通用场景", Language: "中文、美式英语"},
		{Value: "zh_female_shuangkuaisisi_moon_bigtts", Label: "爽快思思", Scene: "通用场景", Language: "中文、美式英语"},
		{Value: "zh_male_wennuanahu_moon_bigtts", Label: "温暖阿虎", Scene: "通用场景", Language: "中文、美式英语"},
		{Value: "zh_male_shaonianzixin_moon_bigtts", Label: "少年梓辛", Scene: "通用场景", Language: "中文、美式英语"},
		{Value: "zh_female_yueyunv_mars_bigtts", Label: "粤语小溏", Scene: "趣味口音", Language: "中文"},
		{Value: "zh_male_yuzhouzixuan_moon_bigtts", Label: "豫州子轩", Scene: "趣味口音", Language: "河南口音"},
		{Value: "zh_female_daimengchuanmei_moon_bigtts", Label: "呆萌川妹", Scene: "趣味口音", Language: "四川口音"},
		{Value: "zh_male_guangxiyuanzhou_moon_bigtts", Label: "广西远舟", Scene: "趣味口音", Language: "广西口音"},
		{Value: "zh_male_zhoujielun_emo_v2_mars_bigtts", Label: "双节棍小哥", Scene: "趣味口音", Language: "台湾口音"},
		{Value: "zh_female_wanwanxiaohe_moon_bigtts", Label: "湾湾小何", Scene: "趣味口音", Language: "台湾口音"},
		{Value: "zh_female_wanqudashu_moon_bigtts", Label: "湾区大叔", Scene: "趣味口音", Language: "广东口音"},
		{Value: "zh_male_guozhoudege_moon_bigtts", Label: "广州德哥", Scene: "趣味口音", Language: "广东口音"},
		{Value: "zh_male_haoyuxiaoge_moon_bigtts", Label: "浩宇小哥", Scene: "趣味口音", Language: "青岛口音"},
		{Value: "zh_male_beijingxiaoye_moon_bigtts", Label: "北京小爷", Scene: "趣味口音", Language: "北京口音"},
		{Value: "zh_male_jingqiangkanye_moon_bigtts", Label: "京腔侃爷", Scene: "趣味口音", Language: "北京口音、美式英语"},
		{Value: "zh_female_meituojieer_moon_bigtts", Label: "妹坨洁儿", Scene: "趣味口音", Language: "长沙口音"},
		{Value: "zh_male_naiqimengwa_mars_bigtts", Label: "奶气萌娃", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_female_popo_mars_bigtts", Label: "婆婆", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_female_gaolengyujie_moon_bigtts", Label: "高冷御姐", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_male_aojiaobazong_moon_bigtts", Label: "傲娇霸总", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_female_meilinvyou_moon_bigtts", Label: "魅力女友", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_male_shenyeboke_moon_bigtts", Label: "深夜播客", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_female_sajiaonvyou_moon_bigtts", Label: "柔美女友", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_female_yuanqinvyou_moon_bigtts", Label: "撒娇学妹", Scene: "角色扮演", Language: "中文"},
		{Value: "zh_male_dongfanghaoran_moon_bigtts", Label: "东方浩然", Scene: "角色扮演", Language: "中文"},
		{Value: "en_male_adam_mars_bigtts", Label: "美式英语 · 亚当", Scene: "外语音色", Language: "美式英语"},
		{Value: "en_female_amanda_mars_bigtts", Label: "美式英语 · 阿曼达", Scene: "外语音色", Language: "美式英语"},
		{Value: "en_male_jackson_mars_bigtts", Label: "美式英语 · 杰克逊", Scene: "外语音色", Language: "美式英语"},
		{Value: "en_male_smith_mars_bigtts", Label: "英式英语 · 史密斯", Scene: "外语音色", Language: "英式英语"},
		{Value: "en_female_anna_mars_bigtts", Label: "英式英语 · 安娜", Scene: "外语音色", Language: "英式英语"},
		{Value: "en_female_sarah_mars_bigtts", Label: "澳洲英语 · 萨拉", Scene: "外语音色", Language: "澳洲英语"},
		{Value: "en_male_dryw_mars_bigtts", Label: "澳洲英语 · 德鲁", Scene: "外语音色", Language: "澳洲英语"},
		{Value: "multi_male_M100_conversation_wvae_bigtts", Label: "西语 · 卢西亚", Scene: "外语音色", Language: "西语"},
		{Value: "multi_zh_male_youyoujunzi_moon_bigtts", Label: "日语 · 光", Scene: "外语音色", Language: "日语"},
		{Value: "multi_female_sophie_conversation_wvae_bigtts", Label: "日语 · 智美", Scene: "外语音色", Language: "日语、西语"},
		{Value: "multi_male_xudong_conversation_wvae_bigtts", Label: "日语 · 正男", Scene: "外语音色", Language: "日语、西语"},
		{Value: "multi_female_maomao_conversation_wvae_bigtts", Label: "日语 · 月", Scene: "外语音色", Language: "日语、西语"},
		{Value: "multi_female_gaolengyujie_moon_bigtts", Label: "日语 · 朱美", Scene: "外语音色", Language: "日语"},
		{Value: "multi_male_jingqiangkanye_moon_bigtts", Label: "日语 · 和音", Scene: "外语音色", Language: "日语、西语"},
		{Value: "multi_female_shuangkuaisisi_moon_bigtts", Label: "日语 · 晴子", Scene: "外语音色", Language: "日语、西语"},
		{Value: "multi_male_wanqudashu_moon_bigtts", Label: "日语 · 广志", Scene: "外语音色", Language: "日语、西语"},
		{Value: "zh_male_M100_conversation_wvae_bigtts", Label: "悠悠君子", Scene: "视频配音", Language: "中文、美式英语"},
		{Value: "zh_female_maomao_conversation_wvae_bigtts", Label: "文静毛毛", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_wenrouxiaoya_moon_bigtts", Label: "温柔小雅", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_tiancaitongsheng_mars_bigtts", Label: "天才童声", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_sunwukong_mars_bigtts", Label: "猴哥", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_xionger_mars_bigtts", Label: "熊二", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_peiqi_mars_bigtts", Label: "佩奇猪", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_wuzetian_mars_bigtts", Label: "武则天", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_gujie_mars_bigtts", Label: "顾姐", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_yingtaowanzi_mars_bigtts", Label: "樱桃丸子", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_chunhui_mars_bigtts", Label: "广告解说", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_shaoergushi_mars_bigtts", Label: "少儿故事", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_silang_mars_bigtts", Label: "四郎", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_qiaopinvsheng_mars_bigtts", Label: "俏皮女声", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_lanxiaoyang_mars_bigtts", Label: "懒音绵宝", Scene: "视频配音", Language: "中文"},
		{Value: "zh_male_dongmanhaimian_mars_bigtts", Label: "亮嗓萌仔", Scene: "视频配音", Language: "中文"},
		{Value: "zh_female_jitangmeimei_mars_bigtts", Label: "鸡汤妹妹", Scene: "视频配音", Language: "中文、美式英语"},
		{Value: "zh_female_tiexinnvsheng_mars_bigtts", Label: "贴心女声", Scene: "视频配音", Language: "中文、美式英语"},
		{Value: "zh_female_mengyatou_mars_bigtts", Label: "萌丫头", Scene: "视频配音", Language: "中文、美式英语"},
		{Value: "zh_male_changtianyi_mars_bigtts", Label: "悬疑解说", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_male_ruyaqingnian_mars_bigtts", Label: "儒雅青年", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_male_baqiqingshu_mars_bigtts", Label: "霸气青叔", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_male_qingcang_mars_bigtts", Label: "擎苍", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_male_yangguangqingnian_mars_bigtts", Label: "活力小哥", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_female_gufengshaoyu_mars_bigtts", Label: "古风少御", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_female_wenroushunv_mars_bigtts", Label: "温柔淑女", Scene: "有声阅读", Language: "中文"},
		{Value: "zh_male_fanjuanqingnian_mars_bigtts", Label: "反卷青年", Scene: "有声阅读", Language: "中文"},
	}
)

// OpenAIAudioVoiceIDs 返回 OpenAI 兼容音频协议的音色 ID 副本。
func OpenAIAudioVoiceIDs() []string { return append([]string(nil), openAIAudioVoiceIDs...) }

// OpenAIAudioFormatValues 返回 OpenAI 兼容音频协议的格式值副本。
func OpenAIAudioFormatValues() []string { return append([]string(nil), openAIAudioFormatValues...) }

// DoubaoAudioFormatValues 返回豆包流式 TTS 的格式值副本。
func DoubaoAudioFormatValues() []string { return append([]string(nil), doubaoAudioFormatValues...) }

// DoubaoAudioVoices 返回豆包 1.0 音色表副本，包含展示所需的全部元数据。
func DoubaoAudioVoices() []DoubaoAudioVoice {
	return append([]DoubaoAudioVoice(nil), doubaoAudioVoices...)
}

// DoubaoDefaultAudioVoice 返回豆包音色表中的默认音色（协议默认仍为空串，按提示词生成）。
func DoubaoDefaultAudioVoice() string { return doubaoDefaultAudioVoice }

// AudioSpeedLimits 返回语速控件窗口副本。
func AudioSpeedLimits() AudioSpeedLimitsSpec { return audioSpeedLimitsSpec }
