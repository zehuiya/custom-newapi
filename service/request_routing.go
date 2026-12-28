package service

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Freeze routing metadata once, before parameter overrides or protocol conversion.
// The endpoint filters and image detection share the same reusable body decode.
func CaptureRequestRoutingMetadata(c *gin.Context) error {
	if _, captured := common.GetContextKey(c, constant.ContextKeyRequestHasImage); captured {
		return nil
	}
	path := c.Request.URL.Path
	isEndpoint := dto.IsChannelEndpointPath(path)
	isGemini := strings.HasPrefix(path, "/v1beta/models/") || strings.HasPrefix(path, "/v1/models/")
	isImageAPI := path == "/v1/images/edits" || path == "/v1/images/generations"
	if !isEndpoint && !isGemini && !isImageAPI && path != "/v1/responses/compact" && path != "/v1/moderations" {
		return nil
	}
	if path == "/v1/images/edits" && c.ContentType() == gin.MIMEMultipartPOSTForm {
		// Multipart edits require an input image. Don't load uploaded files twice.
		common.SetContextKey(c, constant.ContextKeyRequestHasImage, true)
		return nil
	}

	var fields map[string]json.RawMessage
	if err := common.UnmarshalBodyReusable(c, &fields); err != nil {
		return err
	}
	if isEndpoint {
		common.SetContextKey(c, constant.ContextKeyRequestReasoningEffort, requestReasoningEffort(path, fields))
	}

	var hasImage bool
	switch {
	case isGemini:
		hasImage = geminiHasImage(fields["contents"])
	case isImageAPI:
		for _, key := range []string{"image", "images", "mask", "image_url"} {
			raw := fields[key]
			if len(raw) > 0 && !bytes.Equal(raw, []byte("null")) && !bytes.Equal(raw, []byte("[]")) && !bytes.Equal(raw, []byte("\"\"")) {
				hasImage = true
				break
			}
		}
	case path == "/v1/responses" || path == "/v1/responses/compact" || path == "/v1/moderations":
		hasImage = messagesHaveImage(fields["input"])
	default:
		hasImage = messagesHaveImage(fields["messages"])
	}
	common.SetContextKey(c, constant.ContextKeyRequestHasImage, hasImage)
	return nil
}

func RequestHasImage(c *gin.Context) bool {
	return c != nil && common.GetContextKeyBool(c, constant.ContextKeyRequestHasImage)
}

// Only inspect protocol content blocks, never text, tool schemas or JSON arguments.
func messagesHaveImage(raw []byte) bool {
	if !bytes.Contains(raw, []byte("image")) && !bytes.Contains(raw, []byte("\\u")) {
		return false
	}
	return anyPart(gjson.ParseBytes(raw), func(item gjson.Result) bool {
		if isImagePart(item) {
			return true
		}
		switch item.Get("type").Str {
		case "computer_call_output", "function_call_output":
			return anyPart(item.Get("output"), isImagePart)
		}
		return anyPart(item.Get("content"), func(part gjson.Result) bool {
			if part.Get("type").Str == "tool_result" {
				return anyPart(part.Get("content"), isImagePart)
			}
			return isImagePart(part)
		})
	})
}

func isImagePart(part gjson.Result) bool {
	switch part.Get("type").Str {
	case "image_url", "input_image", "image":
		return true
	}
	return false
}

func geminiHasImage(raw []byte) bool {
	return anyPart(gjson.ParseBytes(raw), func(content gjson.Result) bool {
		return anyPart(content.Get("parts"), func(part gjson.Result) bool {
			for _, key := range []string{"inlineData", "inline_data", "fileData", "file_data"} {
				data := part.Get(key)
				if data.Exists() {
					mime := data.Get("mimeType").Str
					if mime == "" {
						mime = data.Get("mime_type").Str
					}
					if strings.HasPrefix(strings.ToLower(mime), "image/") {
						return true
					}
				}
			}
			return false
		})
	})
}

func anyPart(parts gjson.Result, matches func(gjson.Result) bool) bool {
	if parts.IsObject() {
		return matches(parts)
	}
	if !parts.IsArray() {
		return false
	}
	found := false
	parts.ForEach(func(_, part gjson.Result) bool {
		found = matches(part)
		return !found
	})
	return found
}
