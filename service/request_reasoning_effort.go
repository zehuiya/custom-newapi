package service

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/gin-gonic/gin"
)

func requestReasoningEffort(path string, fields map[string]json.RawMessage) *dto.RequestReasoningEffort {
	effort := &dto.RequestReasoningEffort{}
	field := "reasoning_effort"
	parent := ""
	switch path {
	case "/v1/responses":
		parent, field = "reasoning", "effort"
	case "/v1/messages":
		parent, field = "output_config", "effort"
	}
	if parent != "" {
		if raw, exists := fields[parent]; exists {
			var nested map[string]json.RawMessage
			if err := common.Unmarshal(raw, &nested); err != nil || nested == nil {
				effort.Present = true
				return effort
			}
			fields = nested
		} else {
			fields = nil
		}
	}
	if raw, exists := fields[field]; exists {
		effort.Present = true
		// A failed string decode (including null) remains present and empty.
		// This preserves legacy handling on unrestricted channels without
		// allowing malformed values to bypass a channel's missing-value rule.
		var value *string
		if err := common.Unmarshal(raw, &value); err == nil && value != nil {
			effort.Value = *value
		}
	}
	return effort
}

func GetRequestReasoningEffort(c *gin.Context) *dto.RequestReasoningEffort {
	if c == nil {
		return nil
	}
	value, _ := common.GetContextKey(c, constant.ContextKeyRequestReasoningEffort)
	effort, _ := value.(*dto.RequestReasoningEffort)
	return effort
}
