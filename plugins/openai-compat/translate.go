package main

import (
	"bufio"
	"chat2api/app/types/responses"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

func buildChatCompletionsPayload(rawResponses []byte, stream bool) ([]byte, string, error) {
	var src map[string]any
	if err := json.Unmarshal(rawResponses, &src); err != nil {
		return nil, "", fmt.Errorf("invalid responses request JSON: %w", err)
	}

	model := strings.TrimSpace(asString(src["model"]))
	if model == "" {
		model = "gpt-4o-mini"
	}

	messages := make([]map[string]any, 0, 8)
	if inst := strings.TrimSpace(asString(src["instructions"])); inst != "" {
		messages = append(messages, map[string]any{
			"role":    "system",
			"content": inst,
		})
	}

	switch inp := src["input"].(type) {
	case string:
		if inp != "" {
			messages = append(messages, map[string]any{
				"role":    "user",
				"content": inp,
			})
		}
	case []any:
		for _, rawItem := range inp {
			item, ok := rawItem.(map[string]any)
			if !ok {
				if s, isStr := rawItem.(string); isStr && s != "" {
					messages = append(messages, map[string]any{"role": "user", "content": s})
				}
				continue
			}
			itemType := strings.ToLower(strings.TrimSpace(asString(item["type"])))
			switch itemType {
			case "function_call":
				callID := strings.TrimSpace(asString(item["call_id"]))
				if callID == "" {
					callID = strings.TrimSpace(asString(item["id"]))
				}
				name := strings.TrimSpace(asString(item["name"]))
				args := asString(item["arguments"])
				tc := map[string]any{
					"id":   callID,
					"type": "function",
					"function": map[string]any{
						"name":      name,
						"arguments": args,
					},
				}
				if len(messages) > 0 && messages[len(messages)-1]["role"] == "assistant" {
					prev := messages[len(messages)-1]
					existing, _ := prev["tool_calls"].([]map[string]any)
					prev["tool_calls"] = append(existing, tc)
				} else {
					messages = append(messages, map[string]any{
						"role":       "assistant",
						"content":    nil,
						"tool_calls": []map[string]any{tc},
					})
				}
			case "function_call_output":
				callID := strings.TrimSpace(asString(item["call_id"]))
				output := asString(item["output"])
				messages = append(messages, map[string]any{
					"role":         "tool",
					"tool_call_id": callID,
					"content":      output,
				})
			case "reasoning":
				// 上游 Chat Completions 历史消息忽略内部 reasoning 块
				continue
			default:
				role := strings.ToLower(strings.TrimSpace(asString(item["role"])))
				if role == "" {
					role = "user"
				}
				content := convertResponsesContentToChat(item["content"])
				if content != nil {
					messages = append(messages, map[string]any{
						"role":    role,
						"content": content,
					})
				}
			}
		}
	}

	if len(messages) == 0 {
		messages = append(messages, map[string]any{"role": "user", "content": ""})
	}

	out := map[string]any{
		"model":    model,
		"messages": messages,
		"stream":   stream,
	}
	if stream {
		out["stream_options"] = map[string]any{"include_usage": true}
	}

	if tools, ok := src["tools"].([]any); ok && len(tools) > 0 {
		chatTools := make([]map[string]any, 0, len(tools))
		for _, rawT := range tools {
			tm, ok := rawT.(map[string]any)
			if !ok {
				continue
			}
			tType := strings.ToLower(strings.TrimSpace(asString(tm["type"])))
			if tType != "function" {
				continue
			}
			if fnObj, hasNested := tm["function"].(map[string]any); hasNested {
				chatTools = append(chatTools, map[string]any{"type": "function", "function": fnObj})
				continue
			}
			name := strings.TrimSpace(asString(tm["name"]))
			if name == "" {
				continue
			}
			fn := map[string]any{"name": name}
			if desc := strings.TrimSpace(asString(tm["description"])); desc != "" {
				fn["description"] = desc
			}
			if params, hasP := tm["parameters"]; hasP && params != nil {
				fn["parameters"] = params
			} else {
				fn["parameters"] = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			if strict, hasS := tm["strict"]; hasS && strict != nil {
				fn["strict"] = strict
			}
			chatTools = append(chatTools, map[string]any{
				"type":     "function",
				"function": fn,
			})
		}
		if len(chatTools) > 0 {
			out["tools"] = chatTools
		}
	}

	if tc, ok := src["tool_choice"]; ok && tc != nil {
		out["tool_choice"] = convertResponsesToolChoiceToChat(tc)
	}
	if temp, ok := src["temperature"]; ok && temp != nil {
		out["temperature"] = temp
	}
	if topP, ok := src["top_p"]; ok && topP != nil {
		out["top_p"] = topP
	}
	if maxOut, ok := src["max_output_tokens"]; ok && maxOut != nil {
		if usesMaxCompletionTokens(model, src) {
			out["max_completion_tokens"] = maxOut
		} else {
			out["max_tokens"] = maxOut
		}
	}
	if user, ok := src["user"].(string); ok && strings.TrimSpace(user) != "" {
		out["user"] = user
	}
	if rCfg, ok := src["reasoning"].(map[string]any); ok {
		if effort := strings.TrimSpace(asString(rCfg["effort"])); effort != "" {
			out["reasoning_effort"] = effort
		}
	}
	if textCfg, ok := src["text"].(map[string]any); ok {
		if fmtCfg, ok := textCfg["format"].(map[string]any); ok {
			fType := strings.TrimSpace(asString(fmtCfg["type"]))
			switch fType {
			case "json_object":
				out["response_format"] = map[string]any{"type": "json_object"}
			case "json_schema":
				rf := map[string]any{"type": "json_schema"}
				if js, hasJS := fmtCfg["json_schema"]; hasJS && js != nil {
					rf["json_schema"] = js
				} else {
					schemaCopy := make(map[string]any, len(fmtCfg))
					for k, v := range fmtCfg {
						if k != "type" {
							schemaCopy[k] = v
						}
					}
					rf["json_schema"] = schemaCopy
				}
				out["response_format"] = rf
			}
		}
	}

	payload, err := json.Marshal(out)
	return payload, model, err
}

func usesMaxCompletionTokens(model string, src map[string]any) bool {
	if rCfg, ok := src["reasoning"].(map[string]any); ok && strings.TrimSpace(asString(rCfg["effort"])) != "" {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(model))
	if slash := strings.LastIndex(lower, "/"); slash >= 0 {
		lower = lower[slash+1:]
	}
	return strings.HasPrefix(lower, "o1") ||
		strings.HasPrefix(lower, "o3") ||
		strings.HasPrefix(lower, "o4") ||
		strings.HasPrefix(lower, "gpt-5")
}

func convertResponsesContentToChat(raw any) any {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		parts := make([]map[string]any, 0, len(v))
		allText := true
		var textBuilder strings.Builder
		for _, pRaw := range v {
			pm, ok := pRaw.(map[string]any)
			if !ok {
				continue
			}
			pType := strings.ToLower(strings.TrimSpace(asString(pm["type"])))
			switch pType {
			case "input_text", "output_text", "text":
				txt := asString(pm["text"])
				textBuilder.WriteString(txt)
				parts = append(parts, map[string]any{"type": "text", "text": txt})
			case "input_image", "image_url":
				allText = false
				var imgURL string
				switch u := pm["image_url"].(type) {
				case string:
					imgURL = u
				case map[string]any:
					imgURL = asString(u["url"])
				}
				if imgURL == "" {
					imgURL = asString(pm["url"])
				}
				if imgURL != "" {
					parts = append(parts, map[string]any{
						"type":      "image_url",
						"image_url": map[string]any{"url": imgURL},
					})
				}
			}
		}
		if allText {
			return textBuilder.String()
		}
		return parts
	default:
		return nil
	}
}

func convertResponsesToolChoiceToChat(tc any) any {
	if m, ok := tc.(map[string]any); ok {
		if asString(m["type"]) == "function" {
			if _, hasNested := m["function"]; hasNested {
				return m
			}
			if name := strings.TrimSpace(asString(m["name"])); name != "" {
				return map[string]any{
					"type":     "function",
					"function": map[string]any{"name": name},
				}
			}
		}
	}
	return tc
}

type chatCompletionUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	TotalTokens         int `json:"total_tokens"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *chatCompletionUsage) toResponsesUsage() *responses.ResponseUsage {
	if u == nil || (u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0) {
		return nil
	}
	tot := u.TotalTokens
	if tot <= 0 {
		tot = u.PromptTokens + u.CompletionTokens
	}
	out := &responses.ResponseUsage{
		InputTokens:  u.PromptTokens,
		OutputTokens: u.CompletionTokens,
		TotalTokens:  tot,
	}
	out.InputTokensDetails.CachedTokens = u.PromptTokensDetails.CachedTokens
	out.OutputTokensDetails.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	return out
}

func convertChatCompletionNonStreamToResponse(data []byte, fallbackModel string) (*responses.Response, error) {
	var src struct {
		ID      string `json:"id"`
		Created int64  `json:"created"`
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage *chatCompletionUsage `json:"usage"`
	}
	if err := json.Unmarshal(data, &src); err != nil {
		return nil, fmt.Errorf("invalid upstream chat.completion JSON: %w", err)
	}
	respID := responses.ResponseID()
	created := src.Created
	if created <= 0 {
		created = time.Now().Unix()
	}
	model := strings.TrimSpace(src.Model)
	if model == "" {
		model = fallbackModel
	}

	output := make([]responses.OutputItem, 0, 2)
	status := "completed"
	var incompleteDetails any

	if len(src.Choices) > 0 {
		ch := src.Choices[0]
		reasoning := ch.Message.ReasoningContent
		if reasoning == "" {
			reasoning = ch.Message.Reasoning
		}
		if strings.TrimSpace(reasoning) != "" {
			output = append(output, responses.ReasoningOutputItem("rs_"+respID, reasoning, "completed"))
		}
		if ch.Message.Content != "" || len(ch.Message.ToolCalls) == 0 {
			output = append(output, responses.TextOutputItem(responses.MessageID(), ch.Message.Content, "completed"))
		}
		for i, tc := range ch.Message.ToolCalls {
			callID := strings.TrimSpace(tc.ID)
			if callID == "" {
				callID = fmt.Sprintf("call_%d", i+1)
			}
			output = append(output, responses.FunctionCallOutputItem(
				fmt.Sprintf("fc_%d", i+1),
				callID,
				tc.Function.Name,
				tc.Function.Arguments,
				"completed",
			))
		}
		if ch.FinishReason == "length" {
			status = "incomplete"
			incompleteDetails = map[string]string{"reason": "max_output_tokens"}
		}
	} else {
		output = append(output, responses.TextOutputItem(responses.MessageID(), "", "completed"))
	}

	return &responses.Response{
		ID:                respID,
		Object:            "response",
		CreatedAt:         created,
		Status:            status,
		IncompleteDetails: incompleteDetails,
		Model:             model,
		Output:            output,
		Usage:             src.Usage.toResponsesUsage(),
	}, nil
}

type streamToolAcc struct {
	itemID      string
	outputIndex int
	callID      string
	name        string
	args        strings.Builder
	added       bool
}

func streamChatCompletionToResponses(body io.Reader, fallbackModel string, emit func(responses.Event) error) (*responses.Response, error) {
	respID := responses.ResponseID()
	created := time.Now().Unix()
	model := fallbackModel

	send := func(ev responses.Event) error {
		if emit == nil {
			return nil
		}
		return emit(ev)
	}

	if err := send(responses.CreatedEvent(respID, model, created)); err != nil {
		return nil, err
	}
	if err := send(responses.InProgressEvent(respID, model, created)); err != nil {
		return nil, err
	}

	br := bufio.NewReaderSize(body, 64*1024)
	nextOutputIndex := 0

	reasoningStarted := false
	reasoningID := "rs_" + respID
	reasoningOutputIdx := 0
	var reasoningBuf strings.Builder

	msgStarted := false
	msgID := responses.MessageID()
	msgOutputIdx := 0
	var textBuf strings.Builder

	toolsByIdx := make(map[int]*streamToolAcc)
	finishReason := ""
	var latestUsage *chatCompletionUsage

	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if payload == "[DONE]" {
					break
				}
				if payload != "" {
					var chunk struct {
						Model   string `json:"model"`
						Choices []struct {
							FinishReason string `json:"finish_reason"`
							Delta        struct {
								Content          string `json:"content"`
								ReasoningContent string `json:"reasoning_content"`
								Reasoning        string `json:"reasoning"`
								ToolCalls        []struct {
									Index    int    `json:"index"`
									ID       string `json:"id"`
									Function struct {
										Name      string `json:"name"`
										Arguments string `json:"arguments"`
									} `json:"function"`
								} `json:"tool_calls"`
							} `json:"delta"`
						} `json:"choices"`
						Usage *chatCompletionUsage `json:"usage"`
					}
					if json.Unmarshal([]byte(payload), &chunk) == nil {
						if strings.TrimSpace(chunk.Model) != "" {
							model = strings.TrimSpace(chunk.Model)
						}
						if chunk.Usage != nil {
							latestUsage = chunk.Usage
						}
						for _, ch := range chunk.Choices {
							if ch.FinishReason != "" {
								finishReason = ch.FinishReason
							}
							rDelta := ch.Delta.ReasoningContent
							if rDelta == "" {
								rDelta = ch.Delta.Reasoning
							}
							if rDelta != "" {
								if !reasoningStarted {
									reasoningStarted = true
									reasoningOutputIdx = nextOutputIndex
									nextOutputIndex++
									rItem := responses.ReasoningOutputItem(reasoningID, "", "in_progress")
									if e := send(responses.OutputItemAddedEvent(respID, reasoningOutputIdx, &rItem)); e != nil {
										return nil, e
									}
								}
								reasoningBuf.WriteString(rDelta)
								if e := send(responses.Event{
									EventID:      responses.EventID(),
									Type:         "response.reasoning_summary_text.delta",
									ResponseID:   respID,
									ItemID:       reasoningID,
									OutputIndex:  reasoningOutputIdx,
									SummaryIndex: responses.IntPtr(0),
									Delta:        rDelta,
								}); e != nil {
									return nil, e
								}
							}

							if ch.Delta.Content != "" {
								if !msgStarted {
									msgStarted = true
									msgOutputIdx = nextOutputIndex
									nextOutputIndex++
									startedItem := responses.TextOutputItemStarted(msgID)
									if e := send(responses.OutputItemAddedEvent(respID, msgOutputIdx, &startedItem)); e != nil {
										return nil, e
									}
									if e := send(responses.ContentPartAddedEvent(respID, msgID, msgOutputIdx, 0, responses.ContentPart{
										Type:        "output_text",
										Text:        "",
										Annotations: []any{},
									})); e != nil {
										return nil, e
									}
								}
								textBuf.WriteString(ch.Delta.Content)
								if e := send(responses.Event{
									EventID:      responses.EventID(),
									Type:         "response.output_text.delta",
									ResponseID:   respID,
									ItemID:       msgID,
									OutputIndex:  msgOutputIdx,
									ContentIndex: 0,
									Delta:        ch.Delta.Content,
								}); e != nil {
									return nil, e
								}
							}

							for _, tc := range ch.Delta.ToolCalls {
								acc, exists := toolsByIdx[tc.Index]
								if !exists {
									acc = &streamToolAcc{
										itemID:      fmt.Sprintf("fc_%s_%d", respID, tc.Index),
										outputIndex: nextOutputIndex,
									}
									nextOutputIndex++
									toolsByIdx[tc.Index] = acc
								}
								if strings.TrimSpace(tc.ID) != "" {
									acc.callID = strings.TrimSpace(tc.ID)
								}
								if strings.TrimSpace(tc.Function.Name) != "" {
									acc.name = strings.TrimSpace(tc.Function.Name)
								}
								if !acc.added && (acc.callID != "" || acc.name != "") {
									if acc.callID == "" {
										acc.callID = fmt.Sprintf("call_%d", tc.Index+1)
									}
									acc.added = true
									fcItem := responses.FunctionCallOutputItem(acc.itemID, acc.callID, acc.name, "", "in_progress")
									if e := send(responses.OutputItemAddedEvent(respID, acc.outputIndex, &fcItem)); e != nil {
										return nil, e
									}
								}
								if tc.Function.Arguments != "" {
									acc.args.WriteString(tc.Function.Arguments)
									if e := send(responses.Event{
										EventID:     responses.EventID(),
										Type:        "response.function_call_arguments.delta",
										ResponseID:  respID,
										ItemID:      acc.itemID,
										OutputIndex: acc.outputIndex,
										Delta:       tc.Function.Arguments,
									}); e != nil {
										return nil, e
									}
								}
							}
						}
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
	}

	output := make([]responses.OutputItem, 0, nextOutputIndex+1)
	if reasoningStarted {
		rText := reasoningBuf.String()
		rDone := responses.ReasoningOutputItem(reasoningID, rText, "completed")
		_ = send(responses.Event{
			EventID:      responses.EventID(),
			Type:         "response.reasoning_summary_text.done",
			ResponseID:   respID,
			ItemID:       reasoningID,
			OutputIndex:  reasoningOutputIdx,
			SummaryIndex: responses.IntPtr(0),
			Text:         rText,
		})
		_ = send(responses.Event{
			EventID:     responses.EventID(),
			Type:        "response.output_item.done",
			ResponseID:  respID,
			OutputIndex: reasoningOutputIdx,
			Item:        &rDone,
		})
		output = append(output, rDone)
	}

	if !msgStarted && len(toolsByIdx) == 0 {
		msgStarted = true
		msgOutputIdx = nextOutputIndex
		nextOutputIndex++
		startedItem := responses.TextOutputItemStarted(msgID)
		_ = send(responses.OutputItemAddedEvent(respID, msgOutputIdx, &startedItem))
		_ = send(responses.ContentPartAddedEvent(respID, msgID, msgOutputIdx, 0, responses.ContentPart{
			Type:        "output_text",
			Text:        "",
			Annotations: []any{},
		}))
	}

	if msgStarted {
		fullText := textBuf.String()
		donePart := responses.ContentPart{Type: "output_text", Text: fullText, Annotations: []any{}}
		doneItem := responses.TextOutputItem(msgID, fullText, "completed")
		_ = send(responses.Event{
			EventID:      responses.EventID(),
			Type:         "response.output_text.done",
			ResponseID:   respID,
			ItemID:       msgID,
			OutputIndex:  msgOutputIdx,
			ContentIndex: 0,
			Text:         fullText,
		})
		_ = send(responses.ContentPartDoneEvent(respID, msgID, msgOutputIdx, 0, donePart))
		_ = send(responses.Event{
			EventID:     responses.EventID(),
			Type:        "response.output_item.done",
			ResponseID:  respID,
			OutputIndex: msgOutputIdx,
			Item:        &doneItem,
		})
		output = append(output, doneItem)
	}

	if len(toolsByIdx) > 0 {
		indices := make([]int, 0, len(toolsByIdx))
		for idx := range toolsByIdx {
			indices = append(indices, idx)
		}
		sort.Ints(indices)
		for _, idx := range indices {
			acc := toolsByIdx[idx]
			if acc.callID == "" {
				acc.callID = fmt.Sprintf("call_%d", idx+1)
			}
			argsStr := acc.args.String()
			doneFC := responses.FunctionCallOutputItem(acc.itemID, acc.callID, acc.name, argsStr, "completed")
			_ = send(responses.Event{
				EventID:     responses.EventID(),
				Type:        "response.function_call_arguments.done",
				ResponseID:  respID,
				ItemID:      acc.itemID,
				OutputIndex: acc.outputIndex,
				Name:        acc.name,
				CallID:      acc.callID,
				Arguments:   argsStr,
			})
			_ = send(responses.Event{
				EventID:     responses.EventID(),
				Type:        "response.output_item.done",
				ResponseID:  respID,
				OutputIndex: acc.outputIndex,
				Item:        &doneFC,
			})
			output = append(output, doneFC)
		}
	}

	var finalEv responses.Event
	if finishReason == "length" {
		finalEv = responses.IncompleteEvent(respID, model, created, "max_output_tokens", output)
	} else {
		finalEv = responses.CompletedEvent(respID, model, created, output)
	}
	if finalEv.Response != nil {
		finalEv.Response.Usage = latestUsage.toResponsesUsage()
	}
	if err := send(finalEv); err != nil {
		return finalEv.Response, err
	}
	return finalEv.Response, nil
}

func asString(v any) string {
	switch s := v.(type) {
	case nil:
		return ""
	case string:
		return s
	default:
		return fmt.Sprint(s)
	}
}
