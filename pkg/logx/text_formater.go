package logx

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

type TextFormatter struct{}

func (f *TextFormatter) Format(entry *Entry) ([]byte, error) {
	var b *bytes.Buffer
	if entry.Buffer != nil {
		b = entry.Buffer
	} else {
		b = &bytes.Buffer{}
	}

	if entry.HasCaller() {
		_, _ = fmt.Fprintf(b, "Func %v():%d\n", entry.Caller.Function, entry.Caller.Line)
	}

	_, _ = fmt.Fprintf(b, "%s %s", entry.Time.Format("2006-01-02 15:04:05.000"), paddedLevel(entry.Level.String()))

	consumed := make(map[string]bool, 12)

	tagText := "-"
	if tag, ok := entry.Data[TagKey]; ok {
		tagText = strings.ToUpper(fmt.Sprintf("%v", tag))
		consumed[TagKey] = true
	}
	_, _ = fmt.Fprintf(b, "%-8s ", tagText)

	_, _ = fmt.Fprintf(b, " %s", entry.Message)

	if schoolId, ok := entry.Data[SchoolIDKey]; ok {
		_, _ = fmt.Fprintf(b, "[%v]\t", schoolId)
		consumed[SchoolIDKey] = true
	}

	{
		userId, uidOk := entry.Data[UserIDKey]
		username, unameOk := entry.Data[UsernameKey]
		if uidOk && unameOk {
			_, _ = fmt.Fprintf(b, "[%v(%v)]\t", username, userId)
			consumed[UserIDKey] = true
			consumed[UsernameKey] = true
		}
	}

	if gUuid, ok := entry.Data[GuuIDKey]; ok {
		_, _ = fmt.Fprintf(b, "%s\t", gUuid)
		consumed[GuuIDKey] = true
	}

	if traceId, ok := entry.Data[TraceIdKey]; ok {
		_, _ = fmt.Fprintf(b, " trace=%v", traceId)
		consumed[TraceIdKey] = true
	}

	if stack, ok := entry.Data[StackKey]; ok {
		_, _ = fmt.Fprintf(b, "%s\t", stack)
		consumed[StackKey] = true
	}

	if len(entry.Data) > len(consumed) {
		writeField := func(key string) {
			if consumed[key] {
				return
			}
			if value, ok := entry.Data[key]; ok {
				_, _ = fmt.Fprintf(b, " %s=%v", key, value)
				consumed[key] = true
			}
		}
		writeField("client")
		writeField("method")
		writeField("status")
		writeField("latency")
		writeField("path")

		rest := make([]string, 0, len(entry.Data))
		for key := range entry.Data {
			if !consumed[key] {
				rest = append(rest, key)
			}
		}
		sort.Strings(rest)
		for _, key := range rest {
			_, _ = fmt.Fprintf(b, " %s=%v", key, entry.Data[key])
		}
	}

	b.WriteByte('\n')
	return b.Bytes(), nil
}

func paddedLevel(level string) string {
	level = strings.ToUpper(level)
	for len(level) < 7 {
		level += " "
	}
	return level
}
