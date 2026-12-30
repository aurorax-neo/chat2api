package completions

import (
	"strings"
	"testing"
)

func execTools() []Tool {
	return []Tool{{
		Type: "function",
		Function: ToolFunction{
			Name:        "exec_command",
			Description: "run a command",
			Parameters: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{"cmd": map[string]interface{}{"type": "string"}},
				"required":   []interface{}{"cmd"},
			},
		},
	}}
}

func TestToolExampleUsesPlaceholderNotEchoHello(t *testing.T) {
	ex := toolExampleCall(execTools())
	if strings.Contains(strings.ToLower(ex), "echo hello") || strings.Contains(ex, `{"cmd":"pwd"}`) {
		t.Fatalf("tool example must not contain a concrete runnable command: %s", ex)
	}
	if !strings.Contains(ex, "<the real command") {
		t.Fatalf("tool example should use a placeholder: %s", ex)
	}
}

func TestRetryNudgeHasNoConcreteExample(t *testing.T) {
	nudge := BuildToolCallRetryNudge(execTools())
	if strings.Contains(strings.ToLower(nudge), "echo hello") {
		// 文案里会提到「不要照抄 echo hello」，但绝不能把它作为示例命令块嵌进去
		if strings.Contains(nudge, "<args_json>") {
			t.Fatalf("retry nudge must not embed an example args_json block: %s", nudge)
		}
	}
	if strings.Contains(nudge, `{"cmd":"echo hello"}`) {
		t.Fatalf("retry nudge must not embed echo hello as example: %s", nudge)
	}
}

func TestPlaceholderToolCallsFiltered(t *testing.T) {
	placeholder := `<Function_chat2api_Start/>
<function_calls>
    <function_call>
        <tool>exec_command</tool>
        <args_json><![CDATA[{"cmd":"echo hello"}]]></args_json>
    </function_call>
</function_calls>`
	if calls := ParseFunctionCallsXML(placeholder, ToolifyTriggerSignal); len(calls) != 0 {
		t.Fatalf("placeholder echo hello call should be filtered, got %+v", calls)
	}
	placeholder2 := `<Function_chat2api_Start/><function_calls><function_call><tool>exec_command</tool><args_json><![CDATA[{"cmd":"<the real command needed for the user's task>"}]]></args_json></function_call></function_calls>`
	if calls := ParseFunctionCallsXML(placeholder2, ToolifyTriggerSignal); len(calls) != 0 {
		t.Fatalf("placeholder arg call should be filtered, got %+v", calls)
	}
	realCall := `<Function_chat2api_Start/>
<function_calls>
    <function_call>
        <tool>exec_command</tool>
        <args_json><![CDATA[{"cmd":"ls -la /tmp"}]]></args_json>
    </function_call>
</function_calls>`
	calls := ParseFunctionCallsXML(realCall, ToolifyTriggerSignal)
	if len(calls) != 1 || calls[0].Name != "exec_command" {
		t.Fatalf("real call should parse, got %+v", calls)
	}
}

func TestNudgeMergedMessageDoesNotContainEchoHello(t *testing.T) {
	msgs := []ApiMessage{{Role: "user", Content: "请创建一个 HTML 文件"}}
	prompt, err := BuildFunctionPrompt(execTools(), nil)
	if err != nil {
		t.Fatal(err)
	}
	msgs = MergeSystemPrompt(msgs, prompt)
	nudge := BuildToolCallNudge(nil, execTools(), msgs[len(msgs)-1])
	msgs = AppendInstructionToLastUserMessage(msgs, nudge)
	for _, m := range msgs {
		text := contentToText(m.Content)
		if strings.Contains(strings.ToLower(text), `{"cmd":"echo hello"}`) || strings.Contains(text, `{"cmd":"pwd"}`) {
			t.Fatalf("merged prompt must not embed concrete command example: %s", text[:300])
		}
	}
}
