package dto

type ChannelSettings struct {
	ForceFormat              bool                   `json:"force_format,omitempty"`
	ForceStream              bool                   `json:"force_stream,omitempty"`
	HTTP1ImageMinBytes       int64                  `json:"http1_image_min_bytes,omitempty"`
	RestoreResponseModel     bool                   `json:"restore_response_model,omitempty"`
	Proxy                    string                 `json:"proxy"`
	PassThroughBodyEnabled   bool                   `json:"pass_through_body_enabled,omitempty"`
	SystemPrompt             string                 `json:"system_prompt,omitempty"`
	SystemPromptOverride     bool                   `json:"system_prompt_override,omitempty"`
	CacheEnabled             bool                   `json:"cache_enabled,omitempty"`
	CacheOverrideEnabled     bool                   `json:"cache_override_enabled,omitempty"`
	CachePercentageMin       *int                   `json:"cache_percentage_min,omitempty"`
	CachePercentageMax       *int                   `json:"cache_percentage_max,omitempty"`
	NoCacheEnabled           bool                   `json:"no_cache_enabled,omitempty"`
	CacheReductionEnabled    bool                   `json:"cache_reduction_enabled,omitempty"`
	CacheReductionPercentage *int                   `json:"cache_reduction_percentage,omitempty"`
	FallbackChannelIDs       []int                  `json:"fallback_channel_ids,omitempty"`
	ResponsesEnabled         *bool                  `json:"responses_enabled,omitempty"`
	MessagesEnabled          *bool                  `json:"messages_enabled,omitempty"`
	ChatCompletionsEnabled   *bool                  `json:"chat_completions_enabled,omitempty"`
	ImageInputEnabled        *bool                  `json:"image_input_enabled,omitempty"`
	ReasoningEffortFilter    *ReasoningEffortFilter `json:"reasoning_effort_filter,omitempty"`
}

const (
	DefaultCachePercentageMin       = 50
	DefaultCachePercentageMax       = 90
	DefaultCacheReductionPercentage = 10
	MaxFallbackChannels             = 20
)

// GetCachePercentageRange returns the configured synthetic cache range while
// preserving the original 50%-90% behavior for channels created before these
// settings existed.
func (s ChannelSettings) GetCachePercentageRange() (int, int) {
	minPercentage := DefaultCachePercentageMin
	maxPercentage := DefaultCachePercentageMax
	if s.CachePercentageMin != nil {
		minPercentage = *s.CachePercentageMin
	}
	if s.CachePercentageMax != nil {
		maxPercentage = *s.CachePercentageMax
	}
	return minPercentage, maxPercentage
}

func (s ChannelSettings) ShouldInjectCache(estimatedPromptTokens int) bool {
	return s.CacheEnabled && !s.NoCacheEnabled && !s.CacheReductionEnabled && estimatedPromptTokens >= 4096
}

func (s ChannelSettings) GetCacheReductionPercentage() int {
	if s.CacheReductionPercentage == nil {
		return DefaultCacheReductionPercentage
	}
	return *s.CacheReductionPercentage
}

// SupportsResponses preserves compatibility for channels created before the
// setting existed. Only an explicit false disables /v1/responses scheduling.
func (s ChannelSettings) SupportsResponses() bool {
	return s.ResponsesEnabled == nil || *s.ResponsesEnabled
}

func (s ChannelSettings) SupportsMessages() bool {
	return s.MessagesEnabled == nil || *s.MessagesEnabled
}

func (s ChannelSettings) SupportsChatCompletions() bool {
	return s.ChatCompletionsEnabled == nil || *s.ChatCompletionsEnabled
}

func (s ChannelSettings) SupportsImageInput() bool {
	return s.ImageInputEnabled == nil || *s.ImageInputEnabled
}

func IsChannelEndpointPath(path string) bool {
	switch path {
	case "/v1/responses", "/v1/messages", "/v1/chat/completions", "/pg/chat/completions":
		return true
	default:
		return false
	}
}

// SupportsRequestPath applies scheduling settings to the client request endpoint,
// independently of any protocol conversion performed for the upstream provider.
func (s ChannelSettings) SupportsRequestPath(path string) bool {
	switch path {
	case "/v1/responses":
		return s.SupportsResponses()
	case "/v1/messages":
		return s.SupportsMessages()
	case "/v1/chat/completions", "/pg/chat/completions":
		return s.SupportsChatCompletions()
	default:
		return true
	}
}

type VertexKeyType string

const (
	VertexKeyTypeJSON   VertexKeyType = "json"
	VertexKeyTypeAPIKey VertexKeyType = "api_key"
)

type AwsKeyType string

const (
	AwsKeyTypeAKSK   AwsKeyType = "ak_sk" // 默认
	AwsKeyTypeApiKey AwsKeyType = "api_key"
)

type ChannelOtherSettings struct {
	AzureResponsesVersion                 string        `json:"azure_responses_version,omitempty"`
	VertexKeyType                         VertexKeyType `json:"vertex_key_type,omitempty"` // "json" or "api_key"
	OpenRouterEnterprise                  *bool         `json:"openrouter_enterprise,omitempty"`
	ClaudeBetaQuery                       bool          `json:"claude_beta_query,omitempty"`                  // Claude 渠道是否强制追加 ?beta=true
	AllowServiceTier                      bool          `json:"allow_service_tier,omitempty"`                 // 是否允许 service_tier 透传（默认过滤以避免额外计费）
	AllowInferenceGeo                     bool          `json:"allow_inference_geo,omitempty"`                // 是否允许 inference_geo 透传（仅 Claude，默认过滤以满足数据驻留合规
	AllowSpeed                            bool          `json:"allow_speed,omitempty"`                        // 是否允许 speed 透传（仅 Claude，默认过滤以避免意外切换推理速度模式）
	AllowSafetyIdentifier                 bool          `json:"allow_safety_identifier,omitempty"`            // 是否允许 safety_identifier 透传（默认过滤以保护用户隐私）
	DisableStore                          bool          `json:"disable_store,omitempty"`                      // 是否禁用 store 透传（默认允许透传，禁用后可能导致 Codex 无法使用）
	AllowIncludeObfuscation               bool          `json:"allow_include_obfuscation,omitempty"`          // 是否允许 stream_options.include_obfuscation 透传（默认过滤以避免关闭流混淆保护）
	ClaudeInputTokensIncludesCache        bool          `json:"claude_input_tokens_includes_cache,omitempty"` // Claude usage 的 input_tokens 是否已包含缓存读/写 tokens
	AwsKeyType                            AwsKeyType    `json:"aws_key_type,omitempty"`
	UpstreamModelUpdateCheckEnabled       bool          `json:"upstream_model_update_check_enabled,omitempty"`        // 是否检测上游模型更新
	UpstreamModelUpdateAutoSyncEnabled    bool          `json:"upstream_model_update_auto_sync_enabled,omitempty"`    // 是否自动同步上游模型更新
	UpstreamModelUpdateLastCheckTime      int64         `json:"upstream_model_update_last_check_time,omitempty"`      // 上次检测时间
	UpstreamModelUpdateLastDetectedModels []string      `json:"upstream_model_update_last_detected_models,omitempty"` // 上次检测到的可加入模型
	UpstreamModelUpdateLastRemovedModels  []string      `json:"upstream_model_update_last_removed_models,omitempty"`  // 上次检测到的可删除模型
	UpstreamModelUpdateIgnoredModels      []string      `json:"upstream_model_update_ignored_models,omitempty"`       // 手动忽略的模型
}

func (s *ChannelOtherSettings) IsOpenRouterEnterprise() bool {
	if s == nil || s.OpenRouterEnterprise == nil {
		return false
	}
	return *s.OpenRouterEnterprise
}
