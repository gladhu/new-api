package relay

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestIsEncryptedReasoningError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		err        *types.NewAPIError
		want       bool
	}{
		{
			name:       "azure encrypted content could not be verified",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "The encrypted content for item rs_0cd7fd73d7f57593016adb1d5791988190b5cbb3e119c6c197 could not be verified. Reason: Encrypted content could not be decrypted or parsed.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "bedrock invalid encrypted reasoning",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "invalid encrypted reasoning",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "bedrock encrypted reasoning created for a different account or provider",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "encrypted reasoning was created for a different account or provider",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "openai error code invalid_encrypted_content",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Invalid encrypted content",
				Code:    "invalid_encrypted_content",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "bedrock bare invalid encrypted content without code",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "invalid encrypted content",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "bedrock bare invalid encrypted view with validation_error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "invalid encrypted view",
				Type:    "invalid_request_error",
				Code:    "validation_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "bedrock message field invalid encrypted content",
			statusCode: http.StatusBadRequest,
			err: types.NewOpenAIError(
				fmt.Errorf("invalid encrypted content"),
				types.ErrorCodeBadResponseStatusCode,
				http.StatusBadRequest,
			),
			want: true,
		},
		{
			name:       "unrelated 400 error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Invalid parameter: 'temperature' is not supported with this model.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "non-400 status code",
			statusCode: http.StatusInternalServerError,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "invalid encrypted reasoning",
			}, http.StatusInternalServerError),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isEncryptedReasoningError(tt.statusCode, tt.err))
		})
	}
}

func TestStripEncryptedReasoningFromResponsesBody(t *testing.T) {
	rawBody := []byte(`{
		"model": "gpt-5.4",
		"input": [
			{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]},
			{"id": "rs_0cd7fd73d7f57593016adb1d5791988190b5cbb3e119c6c197", "type": "reasoning", "summary": [], "encrypted_content": "gAAAAAB..."},
			{"type": "function_call", "id": "fc_1", "call_id": "call_1", "name": "ls", "arguments": "{}"},
			{"type": "function_call_output", "call_id": "call_1", "output": "ok"}
		],
		"include": ["reasoning.encrypted_content"],
		"store": false
	}`)

	strippedBody, stripped := stripEncryptedReasoningFromResponsesBody(rawBody)
	require.True(t, stripped)

	inputArr := gjson.GetBytes(strippedBody, "input").Array()
	require.Len(t, inputArr, 3)
	assert.Equal(t, "message", inputArr[0].Get("type").String())
	assert.Equal(t, "function_call", inputArr[1].Get("type").String())
	assert.Equal(t, "function_call_output", inputArr[2].Get("type").String())
	assert.Equal(t, "reasoning.encrypted_content", gjson.GetBytes(strippedBody, "include.0").String())

	// Calling a second time on already stripped body returns false.
	_, strippedAgain := stripEncryptedReasoningFromResponsesBody(strippedBody)
	assert.False(t, strippedAgain)
}

func TestStripEncryptedReasoningRemovesNestedAndCompactionCiphertext(t *testing.T) {
	rawBody := []byte(`{
		"model": "gpt-5.6-sol",
		"input": [
			{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]},
			{"type": "compaction", "id": "cmp_1", "encrypted_content": "gAAAAAB-compaction"},
			{
				"type": "message",
				"role": "assistant",
				"content": [
					{"type": "output_text", "text": "answer", "encrypted_content": "gAAAAAB-part"},
					{"type": "reasoning", "id": "rs_nested", "summary": [], "encrypted_content": "gAAAAAB-nested"}
				]
			},
			{"type": "function_call_output", "call_id": "call_1", "output": "ok", "encrypted_content": "gAAAAAB-output"}
		]
	}`)

	strippedBody, stripped := stripEncryptedReasoningFromResponsesBody(rawBody)
	require.True(t, stripped)

	inputArr := gjson.GetBytes(strippedBody, "input").Array()
	require.Len(t, inputArr, 3)
	assert.Equal(t, "message", inputArr[0].Get("type").String())
	assert.Equal(t, "message", inputArr[1].Get("type").String())
	assert.Equal(t, "answer", inputArr[1].Get("content.0.text").String())
	assert.False(t, inputArr[1].Get("content.0.encrypted_content").Exists())
	assert.Equal(t, int64(1), inputArr[1].Get("content.#").Int())
	assert.Equal(t, "function_call_output", inputArr[2].Get("type").String())
	assert.Equal(t, "ok", inputArr[2].Get("output").String())
	assert.False(t, inputArr[2].Get("encrypted_content").Exists())
	assert.NotContains(t, string(strippedBody), "encrypted_content")
}

func TestResponsesHelperRetriesAfterStrippingEncryptedReasoning(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.Equal(t, "reasoning", gjson.GetBytes(bodyBytes, "input.1.type").String())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"The encrypted content for item rs_0cd7fd73d7f57593016adb1d5791988190b5cbb3e119c6c197 could not be verified. Reason: Encrypted content could not be decrypted or parsed.","type":"invalid_request_error"}}`))
			return
		}

		inputArr := gjson.GetBytes(bodyBytes, "input").Array()
		require.Len(t, inputArr, 2)
		assert.Equal(t, "message", inputArr[0].Get("type").String())
		assert.Equal(t, "function_call_output", inputArr[1].Get("type").String())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-5.4",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": "done"}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5.4")

	req := &dto.OpenAIResponsesRequest{
		Model: "gpt-5.4",
		Input: json.RawMessage(`[
			{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
			{"id":"rs_0cd7fd73d7f57593016adb1d5791988190b5cbb3e119c6c197","type":"reasoning","encrypted_content":"gAAAAAB..."},
			{"type":"function_call_output","call_id":"call_1","output":"ok"}
		]`),
	}

	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		OriginModelName: "gpt-5.4",
		RequestURLPath:  "/v1/responses",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelId:         1,
			ChannelBaseUrl:    upstream.URL,
			UpstreamModelName: "gpt-5.4",
			ApiType:           constant.APITypeOpenAI,
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{},
		},
	}
	info.PriceData.UsePrice = true

	apiErr := ResponsesHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "resp_ok", gjson.GetBytes(recorder.Body.Bytes(), "id").String())

	// Also verify info.Request was stripped in-place for any subsequent outer retries.
	var updatedInput []map[string]any
	require.NoError(t, common.Unmarshal(req.Input, &updatedInput))
	require.Len(t, updatedInput, 2)
}

func TestIsUnsupportedSearchContentTypesError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		err        *types.NewAPIError
		want       bool
	}{
		{
			name:       "web search tools search_content_types not supported",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "The 'search_content_types' field is not supported for web search tools.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "unknown parameter search_content_types",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Unknown parameter: 'tools[0].search_content_types'.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "extra inputs not permitted for search_content_types",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "tools.0.search_content_types: Extra inputs are not permitted",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "unrelated 400 error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Invalid parameter: 'temperature' is not supported with this model.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "non-400 status code",
			statusCode: http.StatusInternalServerError,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "The 'search_content_types' field is not supported for web search tools.",
			}, http.StatusInternalServerError),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isUnsupportedSearchContentTypesError(tt.statusCode, tt.err))
		})
	}
}

func TestStripSearchContentTypesFromResponsesBody(t *testing.T) {
	rawBody := []byte(`{
		"model": "gpt-6.1-sol",
		"input": [
			{
				"type": "additional_tools",
				"role": "developer",
				"tools": [
					{"type": "web_search", "external_web_access": true, "search_content_types": ["text", "image"]}
				]
			},
			{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]}
		],
		"tools": [
			{"type": "web_search", "external_web_access": true, "search_content_types": ["text", "image"]},
			{"type": "function", "name": "exec", "parameters": {}}
		]
	}`)

	strippedBody, stripped := stripSearchContentTypesFromResponsesBody(rawBody)
	require.True(t, stripped)
	assert.Equal(t, "web_search", gjson.GetBytes(strippedBody, "tools.0.type").String())
	assert.True(t, gjson.GetBytes(strippedBody, "tools.0.external_web_access").Bool())
	assert.False(t, gjson.GetBytes(strippedBody, "tools.0.search_content_types").Exists())
	assert.Equal(t, "exec", gjson.GetBytes(strippedBody, "tools.1.name").String())
	assert.False(t, gjson.GetBytes(strippedBody, "input.0.tools.0.search_content_types").Exists())

	_, strippedAgain := stripSearchContentTypesFromResponsesBody(strippedBody)
	assert.False(t, strippedAgain)
}

func TestResponsesHelperRetriesAfterStrippingSearchContentTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.True(t, gjson.GetBytes(bodyBytes, "tools.0.search_content_types").Exists())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"The 'search_content_types' field is not supported for web search tools.","type":"invalid_request_error"}}`))
			return
		}

		assert.Equal(t, "web_search", gjson.GetBytes(bodyBytes, "tools.0.type").String())
		assert.True(t, gjson.GetBytes(bodyBytes, "tools.0.external_web_access").Bool())
		assert.False(t, gjson.GetBytes(bodyBytes, "tools.0.search_content_types").Exists())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6.1-sol",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": "done"}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	req := &dto.OpenAIResponsesRequest{
		Model: "gpt-6.1-sol",
		Input: json.RawMessage(`[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`),
		Tools: json.RawMessage(`[{"type":"web_search","external_web_access":true,"search_content_types":["text","image"]}]`),
	}

	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		OriginModelName: "gpt-6.1-sol",
		RequestURLPath:  "/v1/responses",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelId:         1,
			ChannelBaseUrl:    upstream.URL,
			UpstreamModelName: "gpt-6.1-sol",
			ApiType:           constant.APITypeOpenAI,
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{},
		},
	}
	info.PriceData.UsePrice = true

	apiErr := ResponsesHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "resp_ok", gjson.GetBytes(recorder.Body.Bytes(), "id").String())

	var updatedTools []map[string]any
	require.NoError(t, common.Unmarshal(req.Tools, &updatedTools))
	require.Len(t, updatedTools, 1)
	assert.NotContains(t, updatedTools[0], "search_content_types")
}

func TestIsToolMaxLengthExceededError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		err        *types.NewAPIError
		want       bool
	}{
		{
			name:       "bedrock tools[11] maxLength error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "tools[11].parameters: 'maxLength' must not exceed 10000.",
				Type:    "invalid_request_error",
				Code:    "validation_error",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "bedrock tools[6] maxLength error",
			statusCode: http.StatusBadRequest,
			err: types.NewOpenAIError(
				fmt.Errorf("tools[6].parameters: 'maxLength' must not exceed 10000."),
				types.ErrorCodeBadResponseStatusCode,
				http.StatusBadRequest,
			),
			want: true,
		},
		{
			name:       "unrelated 400 error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Unsupported parameter: 'temperature' is not supported with this model.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "non-400 status",
			statusCode: http.StatusInternalServerError,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "tools[6].parameters: 'maxLength' must not exceed 10000.",
				Type:    "server_error",
			}, http.StatusInternalServerError),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isToolMaxLengthExceededError(tt.statusCode, tt.err))
		})
	}
}

func TestParseToolMaxLengthLimit(t *testing.T) {
	assert.Equal(t, 10000, parseToolMaxLengthLimit(types.WithOpenAIError(types.OpenAIError{
		Message: "tools[11].parameters: 'maxLength' must not exceed 10000.",
	}, http.StatusBadRequest)))
	assert.Equal(t, 50000, parseToolMaxLengthLimit(types.WithOpenAIError(types.OpenAIError{
		Message: "tools[3].parameters: 'maxLength' must not exceed 50000.",
	}, http.StatusBadRequest)))
	assert.Equal(t, defaultToolMaxLengthLimit, parseToolMaxLengthLimit(types.WithOpenAIError(types.OpenAIError{
		Message: "tools[3].parameters: maxLength exceeds allowed limit",
	}, http.StatusBadRequest)))
}

func TestStripToolMaxLengthFromResponsesBody(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-6.1-sol",
		"tools": [
			{"type": "function", "name": "ok", "parameters": {"type": "object", "properties": {"q": {"type": "string", "maxLength": 10000}}}},
			{"type": "function", "name": "big", "parameters": {"type": "object", "properties": {"body": {"type": "string", "maxLength": 100000, "minLength": 1}, "tags": {"type": "array", "items": {"type": "string", "maxLength": 9007199254740991}}}, "anyOf": [{"maxLength": 10001}, {"maxLength": "20000"}]}}
		],
		"input": [
			{"type": "additional_tools", "tools": [
				{"type": "function", "name": "lite_big", "parameters": {"type": "object", "properties": {"text": {"type": "string", "maxLength": 20000}}}}
			]},
			{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hi"}]}
		]
	}`)

	strippedBody, stripped := stripToolMaxLengthFromResponsesBody(raw, 10000)
	require.True(t, stripped)
	assert.Equal(t, int64(10000), gjson.GetBytes(strippedBody, "tools.0.parameters.properties.q.maxLength").Int())
	assert.False(t, gjson.GetBytes(strippedBody, "tools.1.parameters.properties.body.maxLength").Exists())
	assert.Equal(t, int64(1), gjson.GetBytes(strippedBody, "tools.1.parameters.properties.body.minLength").Int())
	assert.False(t, gjson.GetBytes(strippedBody, "tools.1.parameters.properties.tags.items.maxLength").Exists())
	assert.False(t, gjson.GetBytes(strippedBody, "tools.1.parameters.anyOf.0.maxLength").Exists())
	assert.Equal(t, "20000", gjson.GetBytes(strippedBody, "tools.1.parameters.anyOf.1.maxLength").String())
	assert.False(t, gjson.GetBytes(strippedBody, "input.0.tools.0.parameters.properties.text.maxLength").Exists())

	_, strippedAgain := stripToolMaxLengthFromResponsesBody(strippedBody, 10000)
	assert.False(t, strippedAgain)
}

func TestResponsesHelperRetriesAfterStrippingToolMaxLength(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.Equal(t, int64(50000), gjson.GetBytes(bodyBytes, "tools.1.parameters.properties.body.maxLength").Int())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"tools[1].parameters: 'maxLength' must not exceed 10000.","type":"invalid_request_error","code":"validation_error"}}`))
			return
		}

		assert.Equal(t, int64(10000), gjson.GetBytes(bodyBytes, "tools.0.parameters.properties.q.maxLength").Int())
		assert.False(t, gjson.GetBytes(bodyBytes, "tools.1.parameters.properties.body.maxLength").Exists())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6.1-sol",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": "done"}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	req := &dto.OpenAIResponsesRequest{
		Model: "gpt-6.1-sol",
		Input: json.RawMessage(`[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`),
		Tools: json.RawMessage(`[
			{"type":"function","name":"ok","parameters":{"type":"object","properties":{"q":{"type":"string","maxLength":10000}}}},
			{"type":"function","name":"big","parameters":{"type":"object","properties":{"body":{"type":"string","maxLength":50000}}}}
		]`),
	}

	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		OriginModelName: "gpt-6.1-sol",
		RequestURLPath:  "/v1/responses",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelId:         1,
			ChannelBaseUrl:    upstream.URL,
			UpstreamModelName: "gpt-6.1-sol",
			ApiType:           constant.APITypeOpenAI,
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{},
		},
	}
	info.PriceData.UsePrice = true

	apiErr := ResponsesHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "resp_ok", gjson.GetBytes(recorder.Body.Bytes(), "id").String())

	var updatedTools []map[string]any
	require.NoError(t, common.Unmarshal(req.Tools, &updatedTools))
	require.Len(t, updatedTools, 2)
	bigParams := updatedTools[1]["parameters"].(map[string]any)
	bigProps := bigParams["properties"].(map[string]any)
	assert.NotContains(t, bigProps["body"].(map[string]any), "maxLength")
}

func TestIsUnknownEnableThinkingError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		err        *types.NewAPIError
		want       bool
	}{
		{
			name:       "azure unknown parameter enable_thinking",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Unknown parameter: 'enable_thinking'.",
				Type:    "invalid_request_error",
				Code:    "unknown_parameter",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "unknown_parameter code with enable_thinking",
			statusCode: http.StatusBadRequest,
			err: types.NewOpenAIError(
				fmt.Errorf("enable_thinking"),
				"unknown_parameter",
				http.StatusBadRequest,
			),
			want: true,
		},
		{
			name:       "ali enable_thinking must stay",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "The value of the enable_thinking parameter is restricted to True.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "unrelated unknown parameter",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Unknown parameter: 'temperature'.",
				Type:    "invalid_request_error",
				Code:    "unknown_parameter",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "non-400 status",
			statusCode: http.StatusInternalServerError,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Unknown parameter: 'enable_thinking'.",
				Code:    "unknown_parameter",
			}, http.StatusInternalServerError),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isUnknownEnableThinkingError(tt.statusCode, tt.err))
		})
	}
}

func TestStripEnableThinkingFromBody(t *testing.T) {
	raw := []byte(`{"model":"gpt-6-luna","enable_thinking":true,"input":[{"type":"message","role":"user","content":"hi"}]}`)
	strippedBody, stripped := stripEnableThinkingFromBody(raw)
	require.True(t, stripped)
	assert.False(t, gjson.GetBytes(strippedBody, "enable_thinking").Exists())
	assert.Equal(t, "gpt-6-luna", gjson.GetBytes(strippedBody, "model").String())
	assert.Equal(t, "hi", gjson.GetBytes(strippedBody, "input.0.content").String())

	_, strippedAgain := stripEnableThinkingFromBody(strippedBody)
	assert.False(t, strippedAgain)
}

func TestResponsesHelperRetriesAfterRemovingEnableThinking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.True(t, gjson.GetBytes(bodyBytes, "enable_thinking").Bool())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unknown parameter: 'enable_thinking'.","type":"invalid_request_error","code":"unknown_parameter"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6-luna",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": "done"}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6-luna")

	req := &dto.OpenAIResponsesRequest{
		Model:          "gpt-6-luna",
		EnableThinking: json.RawMessage(`true`),
		Input:          json.RawMessage(`[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`),
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		OriginModelName: "gpt-6-luna",
		RequestURLPath:  "/v1/responses",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelId:         21,
			ChannelBaseUrl:    upstream.URL,
			UpstreamModelName: "gpt-6-luna",
			ApiType:           constant.APITypeOpenAI,
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{},
		},
	}
	info.PriceData.UsePrice = true

	apiErr := ResponsesHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Nil(t, req.EnableThinking)
}

func TestTextHelperRetriesAzureChatAfterRemovingEnableThinking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.True(t, gjson.GetBytes(bodyBytes, "enable_thinking").Bool())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unknown parameter: 'enable_thinking'.","type":"invalid_request_error","code":"unknown_parameter"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
		assert.Contains(t, r.URL.Path, "/responses")

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6-luna",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": ""}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAzure)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6-luna")

	req := &dto.GeneralOpenAIRequest{
		Model:          "gpt-6-luna",
		EnableThinking: json.RawMessage(`true`),
		Messages:       []dto.Message{{Role: "user", Content: "hi"}},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-6-luna",
		RequestURLPath:  "/v1/chat/completions",
		Request:         req,
	}
	info.PriceData.UsePrice = true

	apiErr := TextHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Nil(t, req.EnableThinking)
}

func TestTextHelperRetriesChatAfterRemovingEnableThinking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.True(t, gjson.GetBytes(bodyBytes, "enable_thinking").Bool())
			assert.Contains(t, r.URL.Path, "/chat/completions")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unknown parameter: 'enable_thinking'.","type":"invalid_request_error","code":"unknown_parameter"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
		assert.Equal(t, "hello", gjson.GetBytes(bodyBytes, "messages.0.content").String())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl_ok",
			"object": "chat.completion",
			"choices": [{"index": 0, "message": {"role": "assistant", "content": ""}, "finish_reason": "stop"}],
			"usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4o")

	req := &dto.GeneralOpenAIRequest{
		Model:          "gpt-4o",
		EnableThinking: json.RawMessage(`true`),
		Messages:       []dto.Message{{Role: "user", Content: "hello"}},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-4o",
		RequestURLPath:  "/v1/chat/completions",
		Request:         req,
	}
	info.PriceData.UsePrice = true

	apiErr := TextHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Nil(t, req.EnableThinking)
}

func TestIsCallIDTooLongError(t *testing.T) {
	longCallIDMessage := "Invalid 'input[7].call_id': string too long. Expected a string with maximum length 64, but got a string with length 88."
	tests := []struct {
		name       string
		statusCode int
		err        *types.NewAPIError
		want       bool
	}{
		{
			name:       "azure call_id length 88",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: longCallIDMessage,
				Type:    "invalid_request_error",
				Code:    "string_above_max_length",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "code only with call_id in message",
			statusCode: http.StatusBadRequest,
			err: types.NewOpenAIError(
				fmt.Errorf("input[8].call_id"),
				"string_above_max_length",
				http.StatusBadRequest,
			),
			want: true,
		},
		{
			name:       "another field is too long",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Invalid 'input[0].content': string too long. Expected a string with maximum length 64, but got a string with length 88.",
				Type:    "invalid_request_error",
				Code:    "string_above_max_length",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "call_id missing is not a length error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Missing required parameter: 'call_id'.",
				Type:    "invalid_request_error",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "non-400 status",
			statusCode: http.StatusInternalServerError,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: longCallIDMessage,
				Code:    "string_above_max_length",
			}, http.StatusInternalServerError),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isCallIDTooLongError(tt.statusCode, tt.err))
		})
	}
}

func TestParseCallIDMaxLength(t *testing.T) {
	assert.Equal(t, 64, parseCallIDMaxLength(types.WithOpenAIError(types.OpenAIError{
		Message: "Invalid 'input[7].call_id': string too long. Expected a string with maximum length 64, but got a string with length 88.",
	}, http.StatusBadRequest)))
	assert.Equal(t, 32, parseCallIDMaxLength(types.WithOpenAIError(types.OpenAIError{
		Message: "Invalid 'input[1].call_id': string too long. Expected a string with maximum length 32.",
	}, http.StatusBadRequest)))
	assert.Equal(t, defaultCallIDMaxLength, parseCallIDMaxLength(types.WithOpenAIError(types.OpenAIError{
		Message: "Invalid 'input[7].call_id': string too long.",
	}, http.StatusBadRequest)))
}

func TestShortenCallIDsInJSON(t *testing.T) {
	longCallID := "call_" + strings.Repeat("a", 83)
	otherLongCallID := "call_" + strings.Repeat("c", 83)
	keptCallID := "call_" + strings.Repeat("b", 59)
	require.Len(t, longCallID, 88)
	require.Len(t, keptCallID, 64)

	raw := []byte(fmt.Sprintf(`{
		"model": "gpt-6.1-sol",
		"input": [
			{"type": "function_call", "id": "fc_1", "call_id": %q, "name": "shell", "arguments": "{}"},
			{"type": "function_call_output", "call_id": %q, "output": "ok"},
			{"type": "function_call", "id": %q, "call_id": %q, "name": "other", "arguments": "{}"},
			{"type": "function_call", "id": "fc_kept", "call_id": %q, "name": "ok", "arguments": "{}"}
		]
	}`, longCallID, longCallID, otherLongCallID, otherLongCallID, keptCallID))

	shortened, ok := shortenCallIDsInJSON(raw, 64)
	require.True(t, ok)
	wantShort := shortenCallID(longCallID, 64)
	otherShort := shortenCallID(otherLongCallID, 64)
	assert.LessOrEqual(t, len(wantShort), 64)
	assert.NotEqual(t, wantShort, otherShort)
	assert.Equal(t, wantShort, gjson.GetBytes(shortened, "input.0.call_id").String())
	assert.Equal(t, wantShort, gjson.GetBytes(shortened, "input.1.call_id").String())
	assert.Equal(t, otherShort, gjson.GetBytes(shortened, "input.2.call_id").String())
	assert.Equal(t, keptCallID, gjson.GetBytes(shortened, "input.3.call_id").String())
	assert.Equal(t, "fc_1", gjson.GetBytes(shortened, "input.0.id").String())
	assert.Equal(t, otherLongCallID, gjson.GetBytes(shortened, "input.2.id").String())
	assert.Equal(t, "shell", gjson.GetBytes(shortened, "input.0.name").String())
	assert.Equal(t, "gpt-6.1-sol", gjson.GetBytes(shortened, "model").String())

	_, shortenedAgain := shortenCallIDsInJSON(shortened, 64)
	assert.False(t, shortenedAgain)

	arrayShortened, arrayOK := shortenCallIDsInJSON([]byte(fmt.Sprintf(`[{"call_id":%q},{"call_id":%q}]`, longCallID, keptCallID)), 64)
	require.True(t, arrayOK)
	assert.Equal(t, wantShort, gjson.GetBytes(arrayShortened, "0.call_id").String())
	assert.Equal(t, keptCallID, gjson.GetBytes(arrayShortened, "1.call_id").String())
}

func TestResponsesHelperRetriesAfterShorteningCallID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	longCallID := "call_" + strings.Repeat("a", 83)
	keptCallID := "call_" + strings.Repeat("b", 59)
	require.Len(t, longCallID, 88)
	require.Len(t, keptCallID, 64)
	input := json.RawMessage(fmt.Sprintf(`[
		{"type":"function_call","id":"fc_1","call_id":%q,"name":"shell","arguments":"{}"},
		{"type":"function_call_output","call_id":%q,"output":"ok"},
		{"type":"function_call","id":"fc_kept","call_id":%q,"name":"ok","arguments":"{}"}
	]`, longCallID, longCallID, keptCallID))

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			require.Equal(t, longCallID, gjson.GetBytes(bodyBytes, "input.0.call_id").String())
			require.Equal(t, longCallID, gjson.GetBytes(bodyBytes, "input.1.call_id").String())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid 'input[7].call_id': string too long. Expected a string with maximum length 64, but got a string with length 88.","type":"invalid_request_error","code":"string_above_max_length"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		shortID := shortenCallID(longCallID, 64)
		assert.Equal(t, shortID, gjson.GetBytes(bodyBytes, "input.0.call_id").String())
		assert.Equal(t, shortID, gjson.GetBytes(bodyBytes, "input.1.call_id").String())
		assert.Equal(t, keptCallID, gjson.GetBytes(bodyBytes, "input.2.call_id").String())
		assert.Equal(t, "fc_1", gjson.GetBytes(bodyBytes, "input.0.id").String())
		assert.LessOrEqual(t, len(shortID), 64)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6.1-sol",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": ""}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	req := &dto.OpenAIResponsesRequest{
		Model: "gpt-6.1-sol",
		Input: input,
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		OriginModelName: "gpt-6.1-sol",
		RequestURLPath:  "/v1/responses",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelId:         32,
			ChannelBaseUrl:    upstream.URL,
			UpstreamModelName: "gpt-6.1-sol",
			ApiType:           constant.APITypeOpenAI,
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{},
		},
	}
	info.PriceData.UsePrice = true

	apiErr := ResponsesHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "resp_ok", gjson.GetBytes(recorder.Body.Bytes(), "id").String())

	shortID := shortenCallID(longCallID, 64)
	assert.Equal(t, shortID, gjson.GetBytes(req.Input, "0.call_id").String())
	assert.Equal(t, shortID, gjson.GetBytes(req.Input, "1.call_id").String())
	assert.Equal(t, keptCallID, gjson.GetBytes(req.Input, "2.call_id").String())
}

const decisionJSONSchema = `{
  "name": "decision",
  "strict": true,
  "schema": {
    "type": "object",
    "properties": {
      "ok": {"type": "boolean"},
      "detail": {
        "type": "object",
        "properties": {"code": {"type": "string"}},
        "additionalProperties": true
      },
      "tags": {
        "type": "array",
        "items": {
          "type": "object",
          "properties": {"id": {"type": "string"}}
        }
      }
    },
    "required": ["ok"],
    "$defs": {
      "note": {
        "type": "object",
        "properties": {"text": {"type": "string"}}
      }
    }
  }
}`

func TestIsAdditionalPropertiesRequiredError(t *testing.T) {
	azureMessage := "Invalid schema for response_format 'decision': In context=(), 'additionalProperties' is required to be supplied and to be false."
	tests := []struct {
		name       string
		statusCode int
		err        *types.NewAPIError
		want       bool
	}{
		{
			name:       "azure response_format schema",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: azureMessage,
				Type:    "invalid_request_error",
				Code:    "invalid_json_schema",
			}, http.StatusBadRequest),
			want: true,
		},
		{
			name:       "other json schema error",
			statusCode: http.StatusBadRequest,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: "Invalid schema for response_format 'decision': In context=(), 'required' is required to be supplied and to be an array.",
				Type:    "invalid_request_error",
				Code:    "invalid_json_schema",
			}, http.StatusBadRequest),
			want: false,
		},
		{
			name:       "non-400 status",
			statusCode: http.StatusInternalServerError,
			err: types.WithOpenAIError(types.OpenAIError{
				Message: azureMessage,
				Code:    "invalid_json_schema",
			}, http.StatusInternalServerError),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isAdditionalPropertiesRequiredError(tt.statusCode, tt.err))
		})
	}
}

func assertAdditionalPropertiesFalse(t *testing.T, body []byte, path string) {
	t.Helper()
	value := gjson.GetBytes(body, path)
	assert.Truef(t, value.Exists(), "%s should be present", path)
	assert.Falsef(t, value.Bool(), "%s should be false", path)
}

func TestCloseAdditionalPropertiesInBody(t *testing.T) {
	chat := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json_schema","json_schema":` + decisionJSONSchema + `}}`)
	closed, ok := closeAdditionalPropertiesInBody(chat)
	require.True(t, ok)
	assert.Equal(t, "hi", gjson.GetBytes(closed, "messages.0.content").String())
	assert.Equal(t, "decision", gjson.GetBytes(closed, "response_format.json_schema.name").String())
	assert.False(t, gjson.GetBytes(closed, "response_format.additionalProperties").Exists())
	assert.False(t, gjson.GetBytes(closed, "response_format.json_schema.additionalProperties").Exists())
	assertAdditionalPropertiesFalse(t, closed, "response_format.json_schema.schema.additionalProperties")
	assert.False(t, gjson.GetBytes(closed, "response_format.json_schema.schema.properties.ok.additionalProperties").Exists())
	assertAdditionalPropertiesFalse(t, closed, "response_format.json_schema.schema.properties.detail.additionalProperties")
	assert.False(t, gjson.GetBytes(closed, "response_format.json_schema.schema.properties.tags.additionalProperties").Exists())
	assertAdditionalPropertiesFalse(t, closed, "response_format.json_schema.schema.properties.tags.items.additionalProperties")
	assertAdditionalPropertiesFalse(t, closed, "response_format.json_schema.schema.$defs.note.additionalProperties")

	_, again := closeAdditionalPropertiesInBody(closed)
	assert.False(t, again)

	responses := []byte(`{"model":"gpt-6.1-sol","input":"hi","text":{"format":{"type":"json_schema","name":"decision","strict":true,"schema":{"type":"object","properties":{"ok":{"type":"boolean"}}}}}}`)
	closedResponses, ok := closeAdditionalPropertiesInBody(responses)
	require.True(t, ok)
	assert.Equal(t, "hi", gjson.GetBytes(closedResponses, "input").String())
	assert.Equal(t, "decision", gjson.GetBytes(closedResponses, "text.format.name").String())
	assert.False(t, gjson.GetBytes(closedResponses, "text.format.additionalProperties").Exists())
	assertAdditionalPropertiesFalse(t, closedResponses, "text.format.schema.additionalProperties")
	assert.False(t, gjson.GetBytes(closedResponses, "text.format.schema.properties.ok.additionalProperties").Exists())

	withPropertiesField := []byte(`{"model":"gpt-4o","response_format":{"type":"json_schema","json_schema":{"name":"cfg","strict":true,"schema":{"type":"object","properties":{"properties":{"type":"string"},"meta":{"type":"object","properties":{"k":{"type":"string"}},"examples":[{"type":"object","properties":{"k":{"type":"string"}}}]}}}}}}`)
	closedPropsField, ok := closeAdditionalPropertiesInBody(withPropertiesField)
	require.True(t, ok)
	assertAdditionalPropertiesFalse(t, closedPropsField, "response_format.json_schema.schema.additionalProperties")
	assert.False(t, gjson.GetBytes(closedPropsField, "response_format.json_schema.schema.properties.additionalProperties").Exists())
	assertAdditionalPropertiesFalse(t, closedPropsField, "response_format.json_schema.schema.properties.meta.additionalProperties")
	assert.False(t, gjson.GetBytes(closedPropsField, "response_format.json_schema.schema.properties.properties.additionalProperties").Exists())
	assert.False(t, gjson.GetBytes(closedPropsField, "response_format.json_schema.schema.properties.meta.examples.0.additionalProperties").Exists())
}

func TestTextHelperRetriesAzureChatAfterClosingAdditionalProperties(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			assert.Contains(t, r.URL.Path, "/responses")
			assert.Equal(t, "decision", gjson.GetBytes(bodyBytes, "text.format.name").String())
			assert.False(t, gjson.GetBytes(bodyBytes, "text.format.schema.additionalProperties").Exists())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid schema for response_format 'decision': In context=(), 'additionalProperties' is required to be supplied and to be false.","type":"invalid_request_error","code":"invalid_json_schema"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		assert.Equal(t, "decision", gjson.GetBytes(bodyBytes, "text.format.name").String())
		assertAdditionalPropertiesFalse(t, bodyBytes, "text.format.schema.additionalProperties")
		assertAdditionalPropertiesFalse(t, bodyBytes, "text.format.schema.properties.detail.additionalProperties")
		assert.False(t, gjson.GetBytes(bodyBytes, "text.format.schema.properties.ok.additionalProperties").Exists())
		assert.Equal(t, "hi", gjson.GetBytes(bodyBytes, "input.0.content").String())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6.1-sol",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": ""}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAzure)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-6.1-sol",
		ResponseFormat: &dto.ResponseFormat{
			Type:       "json_schema",
			JsonSchema: json.RawMessage(decisionJSONSchema),
		},
		Messages: []dto.Message{{Role: "user", Content: "hi"}},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-6.1-sol",
		RequestURLPath:  "/v1/chat/completions",
		Request:         req,
	}
	info.PriceData.UsePrice = true

	apiErr := TextHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assertAdditionalPropertiesFalse(t, req.ResponseFormat.JsonSchema, "schema.additionalProperties")
	assertAdditionalPropertiesFalse(t, req.ResponseFormat.JsonSchema, "schema.properties.detail.additionalProperties")
}

func TestTextHelperRetriesChatAfterClosingAdditionalProperties(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			assert.Contains(t, r.URL.Path, "/chat/completions")
			assert.False(t, gjson.GetBytes(bodyBytes, "response_format.json_schema.schema.additionalProperties").Exists())
			assert.Equal(t, "hello", gjson.GetBytes(bodyBytes, "messages.0.content").String())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid schema for response_format 'decision': In context=(), 'additionalProperties' is required to be supplied and to be false.","type":"invalid_request_error","code":"invalid_json_schema"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		assert.Equal(t, "hello", gjson.GetBytes(bodyBytes, "messages.0.content").String())
		assert.Equal(t, "decision", gjson.GetBytes(bodyBytes, "response_format.json_schema.name").String())
		assertAdditionalPropertiesFalse(t, bodyBytes, "response_format.json_schema.schema.additionalProperties")
		assertAdditionalPropertiesFalse(t, bodyBytes, "response_format.json_schema.schema.properties.detail.additionalProperties")
		assert.False(t, gjson.GetBytes(bodyBytes, "response_format.json_schema.additionalProperties").Exists())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl_ok",
			"object": "chat.completion",
			"choices": [{"index": 0, "message": {"role": "assistant", "content": ""}, "finish_reason": "stop"}],
			"usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4o")

	req := &dto.GeneralOpenAIRequest{
		Model: "gpt-4o",
		ResponseFormat: &dto.ResponseFormat{
			Type:       "json_schema",
			JsonSchema: json.RawMessage(decisionJSONSchema),
		},
		Messages: []dto.Message{{Role: "user", Content: "hello"}},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-4o",
		RequestURLPath:  "/v1/chat/completions",
		Request:         req,
	}
	info.PriceData.UsePrice = true

	apiErr := TextHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assertAdditionalPropertiesFalse(t, req.ResponseFormat.JsonSchema, "schema.additionalProperties")
}

func TestResponsesHelperRetriesAfterClosingAdditionalProperties(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		if attempt == 1 {
			assert.False(t, gjson.GetBytes(bodyBytes, "text.format.schema.additionalProperties").Exists())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid schema for response_format 'decision': In context=(), 'additionalProperties' is required to be supplied and to be false.","type":"invalid_request_error","code":"invalid_json_schema"}}`))
			return
		}
		require.Equal(t, int32(2), attempt)
		assertAdditionalPropertiesFalse(t, bodyBytes, "text.format.schema.additionalProperties")
		assertAdditionalPropertiesFalse(t, bodyBytes, "text.format.schema.properties.detail.additionalProperties")
		assert.Equal(t, "hi", gjson.GetBytes(bodyBytes, "input.0.content.0.text").String())

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"id": "resp_ok",
			"object": "response",
			"status": "completed",
			"model": "gpt-6.1-sol",
			"output": [
				{
					"type": "message",
					"id": "msg_1",
					"status": "completed",
					"role": "assistant",
					"content": [{"type": "output_text", "text": "done"}]
				}
			],
			"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
		}`))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAzure)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	req := &dto.OpenAIResponsesRequest{
		Model: "gpt-6.1-sol",
		Input: json.RawMessage(`[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`),
		Text:  json.RawMessage(`{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` + gjson.Get(decisionJSONSchema, "schema").Raw + `}}`),
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		OriginModelName: "gpt-6.1-sol",
		RequestURLPath:  "/v1/responses",
		Request:         req,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeAzure,
			ChannelId:         32,
			ChannelBaseUrl:    upstream.URL,
			UpstreamModelName: "gpt-6.1-sol",
			ApiType:           constant.APITypeOpenAI,
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{},
		},
	}
	info.PriceData.UsePrice = true

	apiErr := ResponsesHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(2), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assertAdditionalPropertiesFalse(t, req.Text, "format.schema.additionalProperties")
	assertAdditionalPropertiesFalse(t, req.Text, "format.schema.properties.detail.additionalProperties")
}

func TestTextHelperKeepsEarlierEnableThinkingRemovalWhenRetryingAdditionalProperties(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		switch attempt {
		case 1:
			assert.True(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
			assert.False(t, gjson.GetBytes(bodyBytes, "response_format.json_schema.schema.additionalProperties").Exists())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unknown parameter: 'enable_thinking'.","type":"invalid_request_error","param":"enable_thinking","code":"unknown_parameter"}}`))
		case 2:
			assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
			assert.False(t, gjson.GetBytes(bodyBytes, "response_format.json_schema.schema.additionalProperties").Exists())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid schema for response_format 'decision': In context=(), 'additionalProperties' is required to be supplied and to be false.","type":"invalid_request_error","code":"invalid_json_schema"}}`))
		default:
			require.Equal(t, int32(3), attempt)
			assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
			assertAdditionalPropertiesFalse(t, bodyBytes, "response_format.json_schema.schema.additionalProperties")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{
				"id": "chatcmpl_ok",
				"object": "chat.completion",
				"choices": [{"index": 0, "message": {"role": "assistant", "content": ""}, "finish_reason": "stop"}],
				"usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
			}`))
		}
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4o")

	req := &dto.GeneralOpenAIRequest{
		Model:          "gpt-4o",
		EnableThinking: json.RawMessage("true"),
		ResponseFormat: &dto.ResponseFormat{
			Type:       "json_schema",
			JsonSchema: json.RawMessage(decisionJSONSchema),
		},
		Messages: []dto.Message{{Role: "user", Content: "hello"}},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-4o",
		RequestURLPath:  "/v1/chat/completions",
		Request:         req,
	}
	info.PriceData.UsePrice = true

	apiErr := TextHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(3), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Nil(t, req.EnableThinking)
	assertAdditionalPropertiesFalse(t, req.ResponseFormat.JsonSchema, "schema.additionalProperties")
}

func TestTextHelperKeepsEarlierEnableThinkingRemovalWhenRetryingAzureAdditionalProperties(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.LogConsumeEnabled = prevLogConsume
	})

	var requestCount int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		attempt := atomic.AddInt32(&requestCount, 1)
		assert.Contains(t, r.URL.Path, "/responses")
		switch attempt {
		case 1:
			assert.True(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
			assert.Equal(t, "decision", gjson.GetBytes(bodyBytes, "text.format.name").String())
			assert.False(t, gjson.GetBytes(bodyBytes, "text.format.schema.additionalProperties").Exists())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unknown parameter: 'enable_thinking'.","type":"invalid_request_error","param":"enable_thinking","code":"unknown_parameter"}}`))
		case 2:
			assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
			assert.False(t, gjson.GetBytes(bodyBytes, "text.format.schema.additionalProperties").Exists())
			assert.Equal(t, "hi", gjson.GetBytes(bodyBytes, "input.0.content").String())
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid schema for response_format 'decision': In context=(), 'additionalProperties' is required to be supplied and to be false.","type":"invalid_request_error","code":"invalid_json_schema"}}`))
		default:
			require.Equal(t, int32(3), attempt)
			assert.False(t, gjson.GetBytes(bodyBytes, "enable_thinking").Exists())
			assertAdditionalPropertiesFalse(t, bodyBytes, "text.format.schema.additionalProperties")
			assertAdditionalPropertiesFalse(t, bodyBytes, "text.format.schema.properties.detail.additionalProperties")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{
				"id": "resp_ok",
				"object": "response",
				"status": "completed",
				"model": "gpt-6.1-sol",
				"output": [
					{
						"type": "message",
						"id": "msg_1",
						"status": "completed",
						"role": "assistant",
						"content": [{"type": "output_text", "text": ""}]
					}
				],
				"usage": {"input_tokens": 0, "output_tokens": 0, "total_tokens": 0}
			}`))
		}
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAzure)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	req := &dto.GeneralOpenAIRequest{
		Model:          "gpt-6.1-sol",
		EnableThinking: json.RawMessage("true"),
		ResponseFormat: &dto.ResponseFormat{
			Type:       "json_schema",
			JsonSchema: json.RawMessage(decisionJSONSchema),
		},
		Messages: []dto.Message{{Role: "user", Content: "hi"}},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-6.1-sol",
		RequestURLPath:  "/v1/chat/completions",
		Request:         req,
	}
	info.PriceData.UsePrice = true

	apiErr := TextHelper(c, info)
	require.Nil(t, apiErr)
	assert.Equal(t, int32(3), atomic.LoadInt32(&requestCount))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Nil(t, req.EnableThinking)
	assertAdditionalPropertiesFalse(t, req.ResponseFormat.JsonSchema, "schema.additionalProperties")
}
