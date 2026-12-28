package service

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
)

type RetryParam struct {
	Ctx                 *gin.Context
	TokenGroup          string
	ModelName           string
	Retry               *int
	TokenLimit          *model.ChannelTokenLimit
	RequestPath         string
	resetNextTry        bool
	selectionConstraint model.ChannelSelectionConstraint

	firstChannelID     int
	fallbackChannelIDs []int
	fallbackIndex      int
	fallbackGroup      string
	attemptIndex       int
	normalRetryStarted bool
}

type RetryChannelSource int

const (
	RetryChannelSourceInitial RetryChannelSource = iota
	RetryChannelSourceFallback
	RetryChannelSourceOriginal
)

func (p *RetryParam) GetRetry() int {
	if p.Retry == nil {
		return 0
	}
	return *p.Retry
}

func (p *RetryParam) GetSelectionConstraint() *model.ChannelSelectionConstraint {
	if p == nil {
		return nil
	}
	p.selectionConstraint.HasImage = RequestHasImage(p.Ctx)
	if p.TokenLimit == nil && !p.selectionConstraint.HasImage && !dto.IsChannelEndpointPath(p.RequestPath) {
		return nil
	}
	p.selectionConstraint.TokenLimit = p.TokenLimit
	p.selectionConstraint.RequestPath = p.RequestPath
	p.selectionConstraint.ReasoningEffort = GetRequestReasoningEffort(p.Ctx)
	return &p.selectionConstraint
}

func (p *RetryParam) SetRetry(retry int) {
	p.Retry = &retry
}

func (p *RetryParam) IncreaseRetry() {
	if p.resetNextTry {
		p.resetNextTry = false
		return
	}
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ResetRetryNextTry() {
	p.resetNextTry = true
}

func (p *RetryParam) ConfigureFallback(firstChannelID int, fallbackChannelIDs []int, fallbackGroup string) {
	p.firstChannelID = firstChannelID
	p.fallbackGroup = fallbackGroup
	p.fallbackIndex = 0
	p.attemptIndex = 0
	p.normalRetryStarted = false
	p.fallbackChannelIDs = p.fallbackChannelIDs[:0]

	seen := make(map[int]struct{}, len(fallbackChannelIDs))
	for _, channelID := range fallbackChannelIDs {
		if channelID <= 0 || channelID == firstChannelID {
			continue
		}
		if _, exists := seen[channelID]; exists {
			continue
		}
		seen[channelID] = struct{}{}
		p.fallbackChannelIDs = append(p.fallbackChannelIDs, channelID)
		if len(p.fallbackChannelIDs) == dto.MaxFallbackChannels {
			break
		}
	}
}

func (p *RetryParam) GetAttemptIndex() int {
	return p.attemptIndex
}

func (p *RetryParam) GetFallbackGroup() string {
	return p.fallbackGroup
}

func (p *RetryParam) NextFallbackChannelID() (int, bool) {
	if p.fallbackIndex >= len(p.fallbackChannelIDs) {
		return 0, false
	}
	channelID := p.fallbackChannelIDs[p.fallbackIndex]
	p.fallbackIndex++
	return channelID, true
}

func (p *RetryParam) PrepareOriginalRetry(maxRetry int) bool {
	if !p.normalRetryStarted {
		if maxRetry < 1 {
			return false
		}
		p.SetRetry(1)
		p.normalRetryStarted = true
	}
	return p.GetRetry() <= maxRetry
}

func (p *RetryParam) HasNextRetry(source RetryChannelSource, maxRetry int) bool {
	if p.fallbackIndex < len(p.fallbackChannelIDs) {
		return true
	}
	if !p.normalRetryStarted {
		return maxRetry >= 1
	}
	if source != RetryChannelSourceOriginal {
		return p.GetRetry() <= maxRetry
	}
	if p.resetNextTry {
		return true
	}
	return p.GetRetry() < maxRetry
}

func (p *RetryParam) AdvanceAfterAttempt(source RetryChannelSource) {
	p.attemptIndex++
	if source == RetryChannelSourceOriginal {
		p.IncreaseRetry()
	}
}

func CacheGetFallbackSatisfiedChannel(param *RetryParam, channelID int) (*model.Channel, error) {
	if param == nil {
		return nil, errors.New("retry parameter is nil")
	}
	channel, err := model.CacheGetChannel(channelID)
	if err != nil {
		return nil, err
	}
	if channel.Status != common.ChannelStatusEnabled {
		return nil, fmt.Errorf("fallback channel #%d is disabled", channelID)
	}
	if !model.IsChannelEnabledForGroupModel(param.GetFallbackGroup(), param.ModelName, channelID) {
		return nil, fmt.Errorf("fallback channel #%d is unavailable for group %s and model %s", channelID, param.GetFallbackGroup(), param.ModelName)
	}
	if !param.GetSelectionConstraint().Satisfies(channel) {
		return nil, fmt.Errorf("fallback channel #%d does not satisfy request constraints", channelID)
	}
	if !channel.HasEnabledKey() {
		return nil, fmt.Errorf("fallback channel #%d has no enabled key", channelID)
	}
	return channel, nil
}

func HasContextLimitedChannelForSelection(c *gin.Context, tokenGroup string, modelName string) bool {
	hasContextLimit, _, _, _ := TokenLimitedChannelFlagsForSelection(c, tokenGroup, modelName)
	return hasContextLimit
}

func TokenLimitedChannelFlagsForSelection(c *gin.Context, tokenGroup string, modelName string) (bool, bool, bool, bool) {
	if tokenGroup == "auto" {
		userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
		hasContextLimit := false
		hasOutputLimit := false
		hasMinInputLimit := false
		hasMaxInputLimit := false
		for _, group := range GetUserAutoGroup(userGroup) {
			groupHasContextLimit, groupHasOutputLimit, groupHasMinInputLimit, groupHasMaxInputLimit := model.TokenLimitedChannelFlagsForGroupModel(group, modelName)
			hasContextLimit = hasContextLimit || groupHasContextLimit
			hasOutputLimit = hasOutputLimit || groupHasOutputLimit
			hasMinInputLimit = hasMinInputLimit || groupHasMinInputLimit
			hasMaxInputLimit = hasMaxInputLimit || groupHasMaxInputLimit
			if hasContextLimit && hasOutputLimit && hasMinInputLimit && hasMaxInputLimit {
				return true, true, true, true
			}
		}
		return hasContextLimit, hasOutputLimit, hasMinInputLimit, hasMaxInputLimit
	}
	return model.TokenLimitedChannelFlagsForGroupModel(tokenGroup, modelName)
}

// CacheGetRandomSatisfiedChannel tries to get a random channel that satisfies the requirements.
// 尝试获取一个满足要求的随机渠道。
//
// For "auto" tokenGroup with cross-group Retry enabled:
// 对于启用了跨分组重试的 "auto" tokenGroup：
//
//   - Each group will exhaust all its priorities before moving to the next group.
//     每个分组会用完所有优先级后才会切换到下一个分组。
//
//   - Uses ContextKeyAutoGroupIndex to track current group index.
//     使用 ContextKeyAutoGroupIndex 跟踪当前分组索引。
//
//   - Uses ContextKeyAutoGroupRetryIndex to track the global Retry count when current group started.
//     使用 ContextKeyAutoGroupRetryIndex 跟踪当前分组开始时的全局重试次数。
//
//   - priorityRetry = Retry - startRetryIndex, represents the priority level within current group.
//     priorityRetry = Retry - startRetryIndex，表示当前分组内的优先级级别。
//
//   - When GetRandomSatisfiedChannel returns nil (priorities exhausted), moves to next group.
//     当 GetRandomSatisfiedChannel 返回 nil（优先级用完）时，切换到下一个分组。
//
// Example flow (2 groups, each with 2 priorities, RetryTimes=3):
// 示例流程（2个分组，每个有2个优先级，RetryTimes=3）：
//
//	Retry=0: GroupA, priority0 (startRetryIndex=0, priorityRetry=0)
//	         分组A, 优先级0
//
//	Retry=1: GroupA, priority1 (startRetryIndex=0, priorityRetry=1)
//	         分组A, 优先级1
//
//	Retry=2: GroupA exhausted → GroupB, priority0 (startRetryIndex=2, priorityRetry=0)
//	         分组A用完 → 分组B, 优先级0
//
//	Retry=3: GroupB, priority1 (startRetryIndex=2, priorityRetry=1)
//	         分组B, 优先级1
func CacheGetRandomSatisfiedChannel(param *RetryParam) (*model.Channel, string, error) {
	var channel *model.Channel
	var err error
	selectGroup := param.TokenGroup
	userGroup := common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup)

	if param.TokenGroup == "auto" {
		if len(setting.GetAutoGroups()) == 0 {
			return nil, selectGroup, errors.New("auto groups is not enabled")
		}
		autoGroups := GetUserAutoGroup(userGroup)

		// startGroupIndex: the group index to start searching from
		// startGroupIndex: 开始搜索的分组索引
		startGroupIndex := 0
		crossGroupRetry := common.GetContextKeyBool(param.Ctx, constant.ContextKeyTokenCrossGroupRetry)

		if lastGroupIndex, exists := common.GetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex); exists {
			if idx, ok := lastGroupIndex.(int); ok {
				startGroupIndex = idx
			}
		}

		for i := startGroupIndex; i < len(autoGroups); i++ {
			autoGroup := autoGroups[i]
			// Calculate priorityRetry for current group
			// 计算当前分组的 priorityRetry
			priorityRetry := param.GetRetry()
			// If moved to a new group, reset priorityRetry and update startRetryIndex
			// 如果切换到新分组，重置 priorityRetry 并更新 startRetryIndex
			if i > startGroupIndex {
				priorityRetry = 0
			}
			logger.LogDebug(param.Ctx, "Auto selecting group: %s, priorityRetry: %d", autoGroup, priorityRetry)

			channel, _ = model.GetRandomSatisfiedChannelWithSelectionConstraint(autoGroup, param.ModelName, priorityRetry, param.GetSelectionConstraint())
			if channel == nil {
				// Current group has no available channel for this model, try next group
				// 当前分组没有该模型的可用渠道，尝试下一个分组
				logger.LogDebug(param.Ctx, "No available channel in group %s for model %s at priorityRetry %d, trying next group", autoGroup, param.ModelName, priorityRetry)
				// 重置状态以尝试下一个分组
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, 0)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				continue
			}
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, autoGroup)
			selectGroup = autoGroup
			logger.LogDebug(param.Ctx, "Auto selected group: %s", autoGroup)

			// Prepare state for next retry
			// 为下一次重试准备状态
			if crossGroupRetry && priorityRetry >= common.RetryTimes {
				// Current group has exhausted all retries, prepare to switch to next group
				// This request still uses current group, but next retry will use next group
				// 当前分组已用完所有重试次数，准备切换到下一个分组
				// 本次请求仍使用当前分组，但下次重试将使用下一个分组
				logger.LogDebug(param.Ctx, "Current group %s retries exhausted (priorityRetry=%d >= RetryTimes=%d), preparing switch to next group for next retry", autoGroup, priorityRetry, common.RetryTimes)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				param.ResetRetryNextTry()
			} else {
				// Stay in current group, save current state
				// 保持在当前分组，保存当前状态
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i)
			}
			break
		}
	} else {
		channel, err = model.GetRandomSatisfiedChannelWithSelectionConstraint(param.TokenGroup, param.ModelName, param.GetRetry(), param.GetSelectionConstraint())
		if err != nil {
			return nil, param.TokenGroup, err
		}
	}
	return channel, selectGroup, nil
}
