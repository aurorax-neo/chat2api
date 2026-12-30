package service

import (
	"bufio"
	"bytes"
	"chat2api/app/types/chat"
	"chat2api/pkg/logx"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

type recoveryPipeReadCloser struct {
	*io.PipeReader
	mu      sync.Mutex
	curBody io.Closer
	closed  bool
}

func (r *recoveryPipeReadCloser) setBody(body io.Closer) {
	r.mu.Lock()
	wasClosed := r.closed
	r.curBody = body
	r.mu.Unlock()
	if wasClosed && body != nil {
		_ = body.Close()
	}
}

func (r *recoveryPipeReadCloser) Close() error {
	err := r.PipeReader.Close()
	r.mu.Lock()
	r.closed = true
	body := r.curBody
	r.curBody = nil
	r.mu.Unlock()
	if body != nil {
		_ = body.Close()
	}
	return err
}

// 上游（chatgpt.com /f/conversation）除了 HTTP 413 外，还会用「HTTP 200 + SSE 流内 error 事件」
// 拒绝过长请求：
//
//	data: {"message":null,"conversation_id":"...","error":"你提交的消息过长，请编辑后重新发送。","error_code":"..."}
//
// 这里把响应体包装成可恢复的流：在首个可见助手正文出现前暂存前置帧（如 thoughts/commentary），
// 一旦检测到 message-too-long 错误，丢弃失败流的前置帧并按 413 压缩/换新会话策略重发拼接；
// 一旦首个可见正文到达则立即冲刷前置帧并零延迟直通后续流，避免失败流的 commentary/thoughts 污染重试流。

// wrapStreamTooLongRecovery 返回包装后的响应；调用方随后照常读取 resp.Body。
func wrapStreamTooLongRecovery(ctx context.Context, chatReq *chat.Request, resp *http.Response, send func(*chat.Request) (*http.Response, error), level *int) *http.Response {
	if resp == nil || resp.Body == nil || resp.StatusCode != http.StatusOK || chatReq == nil || send == nil {
		return resp
	}
	pr, pw := io.Pipe()
	rc := &recoveryPipeReadCloser{PipeReader: pr, curBody: resp.Body}
	go func() {
		defer pw.Close()
		curResp := resp
		defer func() {
			if curResp != nil && curResp.Body != nil {
				_ = curResp.Body.Close()
			}
		}()
		log := logx.WithContext(ctx)
		attempts := 0
		for {
			if ctx != nil && ctx.Err() != nil {
				return
			}
			br := bufio.NewReaderSize(curResp.Body, 64*1024)
			contentSeen := false
			restarted := false
			var preBuf bytes.Buffer
			for {
				if ctx != nil && ctx.Err() != nil {
					return
				}
				line, err := readBoundedSSELine(br, maxGatewaySSELineBytes)
				if len(line) > 0 && !contentSeen && isStreamTooLongErrorLine(line) && attempts < chat413MaxAttempts {
					attempts++
					recovered, newResp := recoverStreamTooLong(ctx, chatReq, send, level)
					if recovered && newResp != nil {
						log.Warnf("upstream stream returned message-too-long error, compacted context and spliced retry stream attempt=%d level=%d conv=%s", attempts, *level, chatReq.ConversationId)
						preBuf.Reset()
						_ = curResp.Body.Close()
						curResp = newResp
						rc.setBody(newResp.Body)
						restarted = true
						break
					}
					// 无法恢复：把暂存前置帧和原错误事件一并冲刷给下游。
					contentSeen = true
					if preBuf.Len() > 0 {
						if _, werr := pw.Write(preBuf.Bytes()); werr != nil {
							return
						}
						preBuf.Reset()
					}
				}
				if len(line) > 0 {
					if !contentSeen && isStreamVisibleContentLine(line) {
						contentSeen = true
						if preBuf.Len() > 0 {
							if _, werr := pw.Write(preBuf.Bytes()); werr != nil {
								return
							}
							preBuf.Reset()
						}
					}
					if contentSeen {
						if _, werr := pw.Write([]byte(line)); werr != nil {
							return
						}
					} else {
						preBuf.WriteString(line)
						// 安全兜底：前置帧超过 256KB 仍无正文或错误时直接放行，防止无界驻留内存。
						if preBuf.Len() > 256*1024 {
							contentSeen = true
							if _, werr := pw.Write(preBuf.Bytes()); werr != nil {
								return
							}
							preBuf.Reset()
						}
					}
				}
				if err != nil {
					if !restarted && preBuf.Len() > 0 {
						_, _ = pw.Write(preBuf.Bytes())
						preBuf.Reset()
					}
					return
				}
			}
			if !restarted {
				return
			}
		}
	}()
	out := *resp
	out.Body = rc
	return &out
}

// isStreamTooLongErrorLine 判断一行 SSE 是否是上游「消息过长」错误事件。
func isStreamTooLongErrorLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "data:") {
		return false
	}
	payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
	if payload == "" || !strings.Contains(payload, "error") {
		return false
	}
	return isUpstreamPayloadTooLargeBody([]byte(payload))
}

// isStreamVisibleContentLine 判断该行是否已经出现助手可见正文/结束标记（出现后不再做恢复替换）。
// 注意：隐藏的 system/assistant 空消息、reasoning_recap、thoughts 等不算可见正文。
func isStreamVisibleContentLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "data:") {
		return false
	}
	payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
	if payload == "" || payload == "[DONE]" {
		return false
	}
	if strings.Contains(payload, "message_marker") || strings.Contains(payload, "/message/content/parts") {
		return true
	}
	var raw map[string]interface{}
	if json.Unmarshal([]byte(payload), &raw) != nil {
		return false
	}
	msg := responseMapValue(raw["message"])
	if len(msg) == 0 {
		if v := responseMapValue(raw["v"]); len(v) > 0 {
			msg = responseMapValue(v["message"])
		}
	}
	if len(msg) == 0 {
		return false
	}
	author := responseMapValue(msg["author"])
	if responseStringValue(author["role"], "") != "assistant" {
		return false
	}
	content := responseMapValue(msg["content"])
	if len(content) == 0 {
		return false
	}
	if ct := strings.ToLower(strings.TrimSpace(responseStringValue(content["content_type"], ""))); ct != "text" {
		return false
	}
	parts, _ := content["parts"].([]interface{})
	for _, p := range parts {
		if s, ok := p.(string); ok && strings.TrimSpace(s) != "" {
			return true
		}
	}
	return false
}

// recoverStreamTooLong 压缩上下文并重发上游请求，返回新的 200 响应（带后续流）。
func recoverStreamTooLong(ctx context.Context, chatReq *chat.Request, send func(*chat.Request) (*http.Response, error), level *int) (bool, *http.Response) {
	log := logx.WithContext(ctx)
	alreadyAdvanced := false
	for tries := 0; tries < chat413MaxAttempts; tries++ {
		if !alreadyAdvanced {
			if !advanceChat413Compaction(chatReq, level) {
				return false, nil
			}
		}
		alreadyAdvanced = false

		newResp, err := send(chatReq)
		if err != nil {
			if isUpstreamUnusualActivityText(err.Error()) {
				if advanceChat413CompactionFresh(chatReq, level) {
					alreadyAdvanced = true
					continue
				}
			}
			log.Warnf("stream recovery resend failed: %v", err)
			return false, nil
		}
		if newResp == nil {
			return false, nil
		}
		if newResp.StatusCode == http.StatusOK {
			return true, newResp
		}
		body, _ := io.ReadAll(io.LimitReader(newResp.Body, 256*1024))
		_ = newResp.Body.Close()
		if newResp.StatusCode == http.StatusForbidden && isUpstreamUnusualActivityBody(body) {
			if advanceChat413CompactionFresh(chatReq, level) {
				alreadyAdvanced = true
				continue
			}
		}
		if (newResp.StatusCode == http.StatusRequestEntityTooLarge || newResp.StatusCode == http.StatusBadRequest) && isUpstreamPayloadTooLargeBody(body) {
			// 下一轮循环顶部会调用 advanceChat413Compaction 单步推进，避免跳级。
			continue
		}
		log.Warnf("stream recovery resend returned status=%d body=%s", newResp.StatusCode, truncateLogBody(body))
		return false, nil
	}
	return false, nil
}
