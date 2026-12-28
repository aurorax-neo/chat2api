package translator

import (
	"strings"
	"testing"
)

func TestChatCompletionToResponse(t *testing.T) {
	raw := []byte(`{"id":"chatcmpl-1","object":"chat.completion","created":1798189000,"model":"gpt-x","choices":[{"index":0,"message":{"role":"assistant","content":"你好"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`)
	resp, err := ChatCompletionToResponse("resp_test", "gpt-x", raw)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ID != "resp_test" || resp.Model != "gpt-x" || len(resp.Output) != 1 {
		t.Fatalf("resp=%+v", resp)
	}
	if resp.Output[0].Content[0].Text != "你好" {
		t.Fatalf("text=%q", resp.Output[0].Content[0].Text)
	}
	if resp.Usage == nil || resp.Usage.TotalTokens != 12 {
		t.Fatalf("usage=%+v", resp.Usage)
	}
}

func TestChatStreamConverter(t *testing.T) {
	conv := NewChatStreamConverter("gpt-x")
	events := conv.Start()
	if len(events) != 2 || events[0].Type != "response.created" {
		t.Fatalf("start events=%+v", events)
	}
	delta1 := []byte(`{"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"he"},"finish_reason":null}]}`)
	delta2 := []byte(`{"id":"c1","choices":[{"index":0,"delta":{"content":"llo"},"finish_reason":null}]}`)
	if evs, err := conv.Convert(delta1); err != nil || len(evs) == 0 {
		t.Fatalf("convert1 err=%v evs=%v", err, evs)
	}
	if evs, err := conv.Convert(delta2); err != nil || len(evs) == 0 || evs[0].Delta != "llo" {
		t.Fatalf("convert2 err=%v evs=%+v", err, evs)
	}
	finish := conv.Finish("stop")
	foundCompleted := false
	var text strings.Builder
	for _, ev := range finish {
		if ev.Type == "response.completed" && ev.Response != nil {
			foundCompleted = true
			for _, item := range ev.Response.Output {
				for _, part := range item.Content {
					text.WriteString(part.Text)
				}
			}
		}
	}
	if !foundCompleted || text.String() != "hello" {
		t.Fatalf("completed=%v text=%q", foundCompleted, text.String())
	}
}

func TestChatStreamConverterToolCalls(t *testing.T) {
	conv := NewChatStreamConverter("gpt-x")
	_ = conv.Start()
	tc1 := []byte(`{"id":"c2","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"get_weather","arguments":""}}]},"finish_reason":null}]}`)
	tc2 := []byte(`{"id":"c2","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":\"杭州\"}"}}]},"finish_reason":null}]}`)
	_, _ = conv.Convert(tc1)
	_, _ = conv.Convert(tc2)
	events := conv.Finish("tool_calls")
	found := false
	for _, ev := range events {
		if ev.Type == "response.completed" && ev.Response != nil {
			for _, item := range ev.Response.Output {
				if item.Type == "function_call" && item.Name == "get_weather" && strings.Contains(item.Arguments, "杭州") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("tool call not converted into completed output")
	}
}
