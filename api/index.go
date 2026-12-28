package handler

import (
	"chat2api/app/conf"
	_ "chat2api/app/platform/anthropic"
	_ "chat2api/app/platform/gemini"
	_ "chat2api/app/platform/openai"
	"chat2api/app/router"
	"chat2api/app/store"
	"chat2api/pkg/logx"
	"context"
	"net/http"
	"sync"

	"github.com/sirupsen/logrus"
)

var initOnce sync.Once

func Handler(w http.ResponseWriter, r *http.Request) {
	initOnce.Do(func() {
		ctx := logx.TagContext(context.Background(), "vercel")
		logx.SetLevel(logrus.DebugLevel)
		logx.SetFormatter(&logx.TextFormatter{})
		conf.InitServerless(ctx)
		if st, err := store.Init(ctx); err != nil {
			logx.WithContext(ctx).Errorf("init management store failed: %+v", err)
		} else {
			st.SetPoolSyncHook(st.SyncPool)
			conf.SetPoolSyncHook(func() {
				if cur := store.Get(); cur != nil {
					cur.SyncPool()
				}
			})
			st.SyncFromLegacyIfEmpty()
		}
	})
	router.HandlerGinEngine(w, r)
}
