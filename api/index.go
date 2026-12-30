package handler

import (
	"chat2api/app/conf"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/router"
	_ "chat2api/app/translator/builtin"
	"chat2api/pkg/logx"
	"context"
	"net/http"
	"sync"
)

var initOnce sync.Once

func Handler(w http.ResponseWriter, r *http.Request) {
	initOnce.Do(func() {
		ctx := logx.TagContext(context.Background(), "vercel")
		logx.SetFormatter(&logx.TextFormatter{})
		conf.InitServerless(ctx)
	})
	router.NormalizeVercelRequest(r)
	router.HandlerServerlessGinEngine(w, r)
}
