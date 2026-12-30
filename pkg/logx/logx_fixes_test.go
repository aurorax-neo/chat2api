package logx

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
)

func TestStackContextAndTextFormatter(t *testing.T) {
	wantErr := errors.New("root cause stack")
	ctx := StackContext(context.Background(), wantErr)
	if got := FromStackContext(ctx); got != wantErr {
		t.Fatalf("FromStackContext returned %v, want %v", got, wantErr)
	}

	ts := time.Date(2026, time.July, 15, 9, 8, 7, 123_000_000, time.UTC)
	entry := &logrus.Entry{
		Time:    ts,
		Level:   logrus.InfoLevel,
		Message: "hello",
		Data: logrus.Fields{
			TagKey:   "req",
			TraceIdKey: "t-1",
			"method": "GET",
		},
	}
	f := &TextFormatter{}
	outBytes, err := f.Format(entry)
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	out := string(outBytes)
	if !strings.HasPrefix(out, "2026-07-15 09:08:07.123 ") {
		t.Fatalf("unexpected timestamp formatting in TextFormatter: %q", out)
	}
	if entry.Data[TagKey] != "req" || entry.Data[TraceIdKey] != "t-1" || entry.Data["method"] != "GET" {
		t.Fatalf("TextFormatter mutated entry.Data in place: %#v", entry.Data)
	}
}
