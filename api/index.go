package handler

import (
	"chat2api/app/conf"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/router"
	_ "chat2api/app/translator/builtin"
	"chat2api/pkg/logx"
	"context"
	"net/http"
	"path"
	"strings"
	"sync"
)

const vercelPathQueryKey = "__vercel_path"

var initOnce sync.Once

// normalizeVercelRequest 兼容 Vercel rewrites 将请求转发到 /api/index?__vercel_path=/... 的路径改写，
// 同时剥离内部查询参数，保留客户端原始查询参数与直接路径透传行为。
func normalizeVercelRequest(r *http.Request) {
	if r == nil || r.URL == nil {
		return
	}
	isEntryPath := r.URL.Path == "/api/index" || r.URL.Path == "/api/index.go"
	rawQuery := r.URL.RawQuery
	hasInternalParam := strings.Contains(rawQuery, vercelPathQueryKey+"=")

	if isEntryPath {
		target := "/"
		if hasInternalParam {
			q := r.URL.Query()
			if vals := q[vercelPathQueryKey]; len(vals) > 0 {
				if rawTarget := strings.TrimSpace(vals[len(vals)-1]); rawTarget != "" {
					target = path.Clean("/" + strings.TrimPrefix(rawTarget, "/"))
				}
			}
			q.Del(vercelPathQueryKey)
			r.URL.RawQuery = q.Encode()
		}
		r.URL.Path = target
		r.URL.RawPath = ""
		if r.RequestURI != "" {
			r.RequestURI = r.URL.RequestURI()
		}
		return
	}

	if hasInternalParam {
		q := r.URL.Query()
		q.Del(vercelPathQueryKey)
		r.URL.RawQuery = q.Encode()
		if r.RequestURI != "" {
			r.RequestURI = r.URL.RequestURI()
		}
	}
}

func Handler(w http.ResponseWriter, r *http.Request) {
	initOnce.Do(func() {
		ctx := logx.TagContext(context.Background(), "vercel")
		logx.SetFormatter(&logx.TextFormatter{})
		conf.InitServerless(ctx)
	})
	normalizeVercelRequest(r)
	router.HandlerServerlessGinEngine(w, r)
}
