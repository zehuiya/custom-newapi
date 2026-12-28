package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestImageInputRouting(t *testing.T) {
	const chat = "/v1/chat/completions"
	const gemini = "/v1beta/models/gemini-2.0-flash:generateContent"
	for _, tc := range []struct {
		name, path, body string
		image            bool
	}{
		{"chat history", chat, `{"messages":[{"role":"user","content":[{"type":"text","text":"see"},{"type":"image_url","image_url":{"url":"https://example.com/a"}}]},{"role":"user","content":"again"}]}`, true},
		{"playground", "/pg/chat/completions", `{"messages":[{"content":[{"type":"image_url","image_url":"data:image/png;base64,AA=="}]}]}`, true},
		{"responses file ID", "/v1/responses", `{"input":[{"role":"user","content":[{"type":"input_image","file_id":"file-1"}]}]}`, true},
		{"computer screenshot", "/v1/responses", `{"input":[{"type":"computer_call_output","output":{"type":"input_image","image_url":"data:image/png;base64,AA=="}}]}`, true},
		{"function output", "/v1/responses/compact", `{"input":[{"type":"function_call_output","output":[{"type":"input_image","file_id":"file-1"}]}]}`, true},
		{"claude url", "/v1/messages", `{"messages":[{"content":[{"type":"image","source":{"type":"url","url":"https://example.com/a"}}]}]}`, true},
		{"claude tool result", "/v1/messages", `{"messages":[{"content":[{"type":"tool_result","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}}]}]}]}`, true},
		{"gemini inline", gemini, `{"contents":[{"parts":[{"inlineData":{"mimeType":"image/jpeg","data":"AA=="}}]}]}`, true},
		{"gemini file", "/v1/models/gemini:streamGenerateContent", `{"contents":[{"parts":[{"file_data":{"mime_type":"IMAGE/PNG","file_uri":"gs://bucket/img"}}]}]}`, true},
		{"moderation", "/v1/moderations", `{"input":[{"type":"image_url","image_url":{"url":"https://example.com/img"}}]}`, true},
		{"edit", "/v1/images/edits", `{"image":["img"]}`, true},
		{"generation reference", "/v1/images/generations", `{"image":"img"}`, true},
		{"text to image", "/v1/images/generations", `{"prompt":"an image","image":null}`, false},
		{"plain url", chat, `{"messages":[{"content":"https://example.com/image.jpg"}]}`, false},
		{"tools and audio", chat, `{"messages":[{"content":[{"type":"text","text":"image_url"},{"type":"input_audio","input_audio":{"data":"AA=="}}],"tool_calls":[{"arguments":{"type":"image_url"}}]}],"tools":[{"type":"image"}]}`, false},
		{"responses text", "/v1/responses", `{"input":"data:image/png;base64,AA==","tools":[{"type":"image_generation"}]}`, false},
		{"claude tool input", "/v1/messages", `{"messages":[{"content":[{"type":"tool_use","input":{"type":"image"}}]}]}`, false},
		{"gemini pdf", gemini, `{"contents":[{"parts":[{"text":"image"},{"inlineData":{"mimeType":"application/pdf","data":"AA=="}}]}]}`, false},
		{"unrelated path", "/v1/embeddings", `{"input":[{"type":"input_image"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, tc.path+"?test=1", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			require.NoError(t, CaptureRequestRoutingMetadata(c))
			require.Equal(t, tc.image, RequestHasImage(c))
			raw, err := io.ReadAll(c.Request.Body)
			require.NoError(t, err)
			require.Equal(t, tc.body, string(raw))
			c.Request.Body = io.NopCloser(strings.NewReader("{}"))
			require.NoError(t, CaptureRequestRoutingMetadata(c))

			p := &RetryParam{Ctx: c, RequestPath: tc.path}
			p.SetRetry(1)
			constraint := p.GetSelectionConstraint()
			require.True(t, constraint.Satisfies(&model.Channel{}))
			enabled := `{"image_input_enabled":true}`
			disabled := `{"image_input_enabled":false}`
			require.True(t, constraint.Satisfies(&model.Channel{Setting: &enabled}))
			require.Equal(t, !tc.image, constraint.Satisfies(&model.Channel{Setting: &disabled}))
		})
	}
}
