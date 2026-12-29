package completions

import (
	"crypto/rand"
	"strings"
)

func GenerateCompletionID(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	if length <= 0 {
		return "chatcmpl-"
	}
	var b strings.Builder
	b.Grow(len("chatcmpl-") + length)
	b.WriteString("chatcmpl-")

	buf := make([]byte, length)
	for b.Len() < len("chatcmpl-")+length {
		if _, err := rand.Read(buf); err != nil {
			// Fallback should never happen in Go 1.24+, fill deterministically if it ever does
			for i := range buf {
				buf[i] = byte(i)
			}
		}
		for _, v := range buf {
			// Rejection sampling: 248 = 62 * 4 eliminates modulo bias
			if v < 248 {
				b.WriteByte(charset[int(v)%len(charset)])
				if b.Len() >= len("chatcmpl-")+length {
					break
				}
			}
		}
	}
	return b.String()
}
