// Package analytics collects daily activity and feature usage off the request path.
package analytics

import "slices"

type DimOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type DimMeta struct {
	Key     string      `json:"key"`
	Label   string      `json:"label"`
	Options []DimOption `json:"options,omitempty"`
}

type FeatureMeta struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Unit        string    `json:"unit"`
	Category    string    `json:"category"`     // voice | ai | device | collaboration
	SubjectType string    `json:"subject_type"` // device | user
	Source      string    `json:"source"`       // collector | rollup_sql
	OwnerSvc    string    `json:"owner_service"`
	SortOrder   int       `json:"sort_order"`
	Since       *string   `json:"since"` // 查询时按 feature_key 动态填充 MIN(stat_date)
	Dims        []DimMeta `json:"dims,omitempty"`
}

const (
	AITalk           = "ai_talk"
	VoIPCall         = "voip_call"
	AIRecognition    = "ai_recognition"
	DeviceCall       = "device_call"
	MultiIntercom    = "multi_intercom"
	DeviceWatch      = "device_watch"
	DeviceShareClaim = "device_share_claim"
)

type Dim struct{ Key, Val string }

var registry = []FeatureMeta{
	{AITalk, "AI对讲", "次", "ai", "device", "collector", "ai-server", 10, nil, nil},
	{VoIPCall, "VOIP功能", "次", "voice", "device", "collector", "voip-server", 20, nil, []DimMeta{{"direction", "方向", []DimOption{{"outbound", "设备外呼"}, {"inbound", "小程序来电"}}}}},
	{AIRecognition, "AI识别", "次", "ai", "device", "rollup_sql", "recognition-server", 30, nil, []DimMeta{{"pipeline", "识别流程", []DimOption{{"audio_direct", "直接语音"}, {"audio_asr_llm", "语音转写识别"}, {"image_batch_llm", "批量图像识别"}}}}},
	{DeviceCall, "设备互呼", "次", "voice", "device", "collector", "call-server", 40, nil, []DimMeta{{"call_type", "通话类型", []DimOption{{"audio", "语音"}, {"video", "视频"}}}}},
	{MultiIntercom, "多人对讲", "次", "voice", "device", "collector", "call-server", 50, nil, nil},
	{DeviceWatch, "实时查看", "次", "device", "device", "collector", "user-server", 60, nil, []DimMeta{{"role", "身份", []DimOption{{"owner", "主人"}, {"guest", "访客"}}}}},
	{DeviceShareClaim, "共享领取", "次", "collaboration", "device", "collector", "user-server", 70, nil, nil},
}

// Registry returns a private copy so report enrichment cannot change validation.
func Registry() []FeatureMeta {
	out := slices.Clone(registry)
	for i, f := range out {
		out[i].Dims = slices.Clone(f.Dims)
		for j, d := range f.Dims {
			out[i].Dims[j].Options = slices.Clone(d.Options)
		}
	}
	return out
}

func valid(feature string, dims []Dim) bool {
	for _, f := range registry {
		if feature != f.Key || f.Source != "collector" {
			continue
		}
		if len(dims) > len(f.Dims) {
			return false
		}
		for i, d := range dims {
			if slices.ContainsFunc(dims[:i], func(prev Dim) bool { return prev.Key == d.Key }) {
				return false
			}
			if !slices.ContainsFunc(f.Dims, func(m DimMeta) bool {
				return m.Key == d.Key && slices.ContainsFunc(m.Options, func(o DimOption) bool { return o.Value == d.Val })
			}) {
				return false
			}
		}
		return true
	}
	return false
}
