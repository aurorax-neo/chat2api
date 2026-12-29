package completions

import (
	"log"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/pkoukk/tiktoken-go"
)

var (
	tokenEncoderOnce sync.Once
	tokenEncoder     *tiktoken.Tiktoken
)

func getTokenEncoder() *tiktoken.Tiktoken {
	tokenEncoderOnce.Do(func() {
		// Align with aurora/util.CountToken: gpt-3.5-turbo encoding.
		enc, err := tiktoken.EncodingForModel("gpt-3.5-turbo")
		if err != nil {
			log.Printf("tiktoken.EncodingForModel error: %v", err)
			return
		}
		tokenEncoder = enc
	})
	return tokenEncoder
}

// CountTokens counts tokens with tiktoken (gpt-3.5-turbo encoding), aligned with aurora.
// Falls back to a rough rune-based estimate only when tokenizer init fails.
func CountTokens(text string) int {
	if text == "" {
		return 0
	}
	// 实测 tiktoken 对超长纯中文文本（如 36 万字符）耗时可达 ~40s，会拖垮大上下文请求与 413 恢复路径；
	// 超过阈值后改用 O(n) 的保守估算（ASCII 约 4 字符/token，非 ASCII 约 1 字/token）。
	if utf8.RuneCountInString(text) > 16000 {
		return cjkAwareApproxTokens(text)
	}
	if enc := getTokenEncoder(); enc != nil {
		return len(enc.Encode(text, nil, nil))
	}
	return approximateTokens(text)
}

// cjkAwareApproxTokens 不依赖 tiktoken 的保守 token 估算。
func cjkAwareApproxTokens(text string) int {
	units := 0
	for _, r := range text {
		if r < 0x80 {
			units++
		} else {
			units += 4
		}
	}
	tokens := (units + 3) / 4
	if tokens < 1 && strings.TrimSpace(text) != "" {
		tokens = 1
	}
	return tokens
}

func approximateTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	runes := utf8.RuneCountInString(text)
	if runes <= 0 {
		return 0
	}
	tokens := (runes + 3) / 4
	if tokens < 1 {
		return 1
	}
	return tokens
}

func CountMessagesTokens(messages []ApiMessage) int {
	// Keep OpenAI-style message overhead while using exact token counts per field.
	total := 0
	for _, message := range messages {
		total += 4 // per-message overhead
		total += CountTokens(contentToText(message.Content))
		if message.Name != "" {
			total += CountTokens(message.Name)
		}
		for _, call := range message.ToolCalls {
			total += CountTokens(call.Function.Name)
			total += CountTokens(call.Function.Arguments)
		}
	}
	if total == 0 {
		return 0
	}
	return total + 2
}
