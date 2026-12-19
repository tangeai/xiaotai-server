package recognition

// Preset image schemes. They are seed data and admin templates only: the host
// never refers to them by name or branches on their content. Every scenario is
// a prompt plus an output schema, so new scenarios need no code.
const (
	ImageSchemeGeneralID = "image-general"
	ImageSchemeWikiID    = "image-wiki"
	ImageSchemeSceneID   = "image-scene"
)

func imageSchemeBase(id, name, desc, prompt string, spec FormatSpec) Scheme {
	critical := DefaultCriticalMinConfidence
	return Scheme{
		ID:          id,
		Name:        name,
		Description: desc,
		Pipeline:    PipelineImageBatchLLM,
		MediaType:   "image",
		OwnerOnly:   true,
		Model:       "qwen3-vl-plus",
		Prompt:      prompt,
		OutputMode:  "text",
		Limits: Limits{
			MaxFileBytes:  DefaultImageFileBytes,
			MaxBatchFiles: DefaultImageBatchFiles,
			MaxBatchBytes: DefaultImageBatchBytes,
		},
		Capabilities: &SchemeCapabilities{ViewMediaEnabled: true, DownloadMediaEnabled: true},
		Retention:    &RetentionConfig{MediaDays: 30, ResultDays: 90},
		Vision: &VisionConfig{
			BatchMode:             BatchModeSingle,
			MaxOutputTokens:       DefaultVisionMaxOutputTokens,
			OutputSchema:          spec,
			SchemaVersion:         1,
			CriticalMinConfidence: &critical,
			URLTTLSeconds:         DefaultVisionURLTTLSeconds,
			Formats:               []string{ContainerJPEG, ContainerPNG, ContainerWebP},
		},
	}
}

// DefaultImageSchemes returns the preset AI 识图 schemes in display order; the
// first one is the default used when a device names no scheme.
func DefaultImageSchemes() []Scheme {
	general := imageSchemeBase(ImageSchemeGeneralID, "通用看图（默认）",
		"回答你对图片的提问；没有提问时描述画面，并同时留意火、烟、有人摔倒等需要提醒的情况",
		"你是智能设备的视觉助手。请结合全部图片回答用户的问题；用户没有提问时，用简洁的中文描述画面里有什么。"+
			"无论用户是否提问，都要主动检查画面中是否出现火焰、烟雾、有人摔倒或倒地等需要提醒的危险迹象：发现时在 alarm 中使用 warning 或 critical，写明 type 和判断依据；没有危险迹象时 alarm.level 填 none。"+
			"回答要直接、准确、口语化，不确定的地方明确说明。",
		FormatSpec{Title: "看图回答", Fields: []Field{
			{Column: Column{Key: "answer", Label: "回答"}, Type: "text", Display: "lead"},
			{Column: Column{Key: "points", Label: "要点"}, Type: "list"},
		}})

	wiki := imageSchemeBase(ImageSchemeWikiID, "识物百科",
		"识别图中的物品、植物、动物等，给出名称、类别、可信度、百科解释和注意事项",
		"你是识物百科助手。请识别图片中最主要的物体，给出它的名称、类别、识别可信度、通俗的百科解释、关键知识点和使用或接触时的注意事项。"+
			"可信度要如实反映把握程度并说明依据；看不清或无法确定时直接说明，不要编造。"+
			"仅当物体本身存在明显危险（例如有毒植物、危险物品）时才在 alarm 中给出 warning，否则 alarm.level 填 none。",
		FormatSpec{Title: "识物百科", Fields: []Field{
			{Column: Column{Key: "name", Label: "名称"}, Type: "text", Display: "headline"},
			{Column: Column{Key: "category", Label: "类别"}, Type: "text"},
			{Column: Column{Key: "confidence", Label: "可信度"}, Type: "text"},
			{Column: Column{Key: "encyclopedia", Label: "百科解释"}, Type: "text", Display: "lead"},
			{Column: Column{Key: "key_points", Label: "关键知识点"}, Type: "list"},
			{Column: Column{Key: "notes", Label: "注意事项"}, Type: "list"},
		}})

	scene := imageSchemeBase(ImageSchemeSceneID, "场景描述",
		"描述画面里有什么、正在发生什么、是什么样的地方，并提示发现和警告",
		"你是场景描述助手。请结合全部图片，说明画面里有什么、正在发生什么、这是什么样的地方（只能写推测并标明“推测”）、有什么值得注意的发现，以及需要提醒的警告。"+
			"拍摄时间和设备信息以系统上下文为准，不要自行猜测。发现火焰、烟雾、有人摔倒或其他危险迹象时，在 alarm 中给出 warning 或 critical 并写明依据，同时在 warnings 中用一句话说明；没有警告时 warnings 为空数组、alarm.level 填 none。",
		FormatSpec{Title: "场景描述", Fields: []Field{
			{Column: Column{Key: "items", Label: "有什么"}, Type: "list", Display: "tags"},
			{Column: Column{Key: "happening", Label: "正在发生什么"}, Type: "text", Display: "lead"},
			{Column: Column{Key: "place", Label: "什么样的地方（推测）"}, Type: "text"},
			{Column: Column{Key: "findings", Label: "发现了什么"}, Type: "list"},
			{Column: Column{Key: "warnings", Label: "警告"}, Type: "list"},
		}})
	return []Scheme{general, wiki, scene}
}

// DefaultImageScheme returns the default general-purpose template.
func DefaultImageScheme() Scheme { return DefaultImageSchemes()[0] }
