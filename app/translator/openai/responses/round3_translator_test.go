package responses

import (
	respTypes "chat2api/app/types/responses"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestTranslatorStopIncludeUsageNonStringMetadataAndFailedStatus(t *testing.T) {
	// 1. Stop + non-string metadata preserved and unmarshalable into responses.ApiReq
	origChat := []byte(`{
		"model": "gpt-6",
		"messages": [{"role": "user", "content": "hi"}],
		"stop": ["STOP_1", "STOP_2"],
		"metadata": {"trace_num": 42, "vip": true},
		"stream": true,
		"stream_options": {"include_usage": true}
	}`)
	convBytes, err := ConvertChatCompletionsRequestToResponses("gpt-6", origChat, true)
	if err != nil {
		t.Fatalf("ConvertChatCompletionsRequestToResponses: %v", err)
	}
	var parsedMap map[string]any
	_ = json.Unmarshal(convBytes, &parsedMap)
	if parsedMap["stop"] == nil {
		t.Fatalf("expected stop field preserved in converted Responses JSON: %s", string(convBytes))
	}
	var apiReq respTypes.ApiReq
	if err := json.Unmarshal(convBytes, &apiReq); err != nil {
		t.Fatalf("expected responses.ApiReq to accept non-string metadata values, got: %v", err)
	}

	// 2. stream_options.include_usage=true -> separate choices:[] usage chunk before [DONE]
	var state any
	compEv := respTypes.CompletedEvent("resp_123", "gpt-6", 1700000000, []respTypes.OutputItem{
		respTypes.TextOutputItem("msg_1", "hello", "completed"),
	})
	compEv.Response.Usage = &respTypes.ResponseUsage{InputTokens: 12, OutputTokens: 5, TotalTokens: 17}
	rawComp, _ := json.Marshal(compEv)
	chunks := ConvertResponsesStreamToChatCompletions(context.Background(), "gpt-6", origChat, convBytes, rawComp, &state)
	joined := ""
	for _, ch := range chunks {
		joined += string(ch)
	}
	if !strings.Contains(joined, `"choices":[]`) || !strings.Contains(joined, `"total_tokens":17`) {
		t.Fatalf("expected separate choices:[] usage chunk when include_usage=true, got:\n%s", joined)
	}

	// 2b. Without include_usage -> no usage field in stream chunks
	var stateNoUsage any
	origNoUsage := []byte(`{"model":"gpt-6","messages":[{"role":"user","content":"hi"}],"stream":true}`)
	chunksNoUsage := ConvertResponsesStreamToChatCompletions(context.Background(), "gpt-6", origNoUsage, convBytes, rawComp, &stateNoUsage)
	joinedNoUsage := ""
	for _, ch := range chunksNoUsage {
		joinedNoUsage += string(ch)
	}
	if strings.Contains(joinedNoUsage, `"total_tokens"`) {
		t.Fatalf("expected no usage chunk when include_usage is omitted, got:\n%s", joinedNoUsage)
	}

	// 3. response.failed must NOT emit finish_reason:"stop"
	var stateFail any
	failEv := respTypes.FailedEvent("resp_fail", "gpt-6", 1700000000, "server_error", "upstream boom")
	rawFail, _ := json.Marshal(failEv)
	failChunks := ConvertResponsesStreamToChatCompletions(context.Background(), "gpt-6", origNoUsage, convBytes, rawFail, &stateFail)
	joinedFail := ""
	for _, ch := range failChunks {
		joinedFail += string(ch)
	}
	if strings.Contains(joinedFail, `"finish_reason":"stop"`) || !strings.Contains(joinedFail, `"error"`) {
		t.Fatalf("expected response.failed to emit error SSE payload instead of finish_reason:stop, got:\n%s", joinedFail)
	}
}
