package app

import (
	"chat2api/app/conf"
	"chat2api/app/env"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/pluginhost"
	"chat2api/app/router"
	"chat2api/app/service"
	"chat2api/app/store"
	_ "chat2api/app/translator/builtin"
	"chat2api/pkg/logx"
	"context"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sirupsen/logrus"
)

func Run(ctx context.Context) {

	cleanups := &stack{}
	{
		logx.SetLevel(logrus.DebugLevel)
		logx.SetFormatter(func() logrus.Formatter {
			return &logx.TextFormatter{}
		}())
		ctx = logx.TagContext(ctx, "initial")
		logx.WithContext(ctx).Infof("application process in PID: %v", os.Getpid())
	}

	// conf
	cleanups.push(conf.Init(ctx))

	// management store (users / groups / api keys / accounts / proxies)
	cleanups.push(initManagementStore(ctx))

	// gin
	cleanups.push(router.Init(ctx))

	switch env.Curr {
	case env.DEV:
	case env.TEST:
	case env.PROD:
	}

	code := 1
	// 信号通道使用缓冲区，避免在高并发日志/清理阶段因接收滞后丢失退出信号。
	s := make(chan os.Signal, 1)
	signal.Notify(s, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	defer signal.Stop(s)
EXIT:
	for {
		switch <-s {
		case syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGINT:
			code = 0
			break EXIT
		case syscall.SIGHUP:
		default:
			break EXIT
		}
	}

	cleanupCtx := logx.TagContext(ctx, "cleanup")
	for cleanups.next() {
		cleanups.pop()(cleanupCtx)
	}
	time.Sleep(time.Second)
	os.Exit(code)
}

type stack struct {
	sync.Mutex
	items []func(context.Context)
}

func (s *stack) pop() func(context.Context) {
	s.Lock()
	defer s.Unlock()
	item := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return item
}

func (s *stack) push(item func(context.Context)) {
	s.Lock()
	defer s.Unlock()
	s.items = append(s.items, item)
}

func (s *stack) next() bool {
	return len(s.items) > 0
}

// initManagementStore 初始化管理存储（SQLite），并把存储账号同步到 token_pool。
func initManagementStore(ctx context.Context) func(context.Context) {
	st, err := store.Init(ctx)
	if err != nil {
		logx.WithContext(ctx).Fatalf("init management store failed: %+v", err)
		return func(context.Context) {}
	}
	st.SetPoolSyncHook(st.SyncPool)
	conf.SetPoolSyncHook(func() {
		if cur := store.Get(); cur != nil {
			cur.SyncPool()
		}
	})
	// 首次启动：从旧 YAML 配置导入账号与本地 key，同步账号池
	st.SyncFromLegacyIfEmpty()

	// 初始化外部平台插件宿主（自动拉起已启用的持久化插件子进程或远程适配器）
	hostVer := resolveHostVersion()
	_, cleanupPlugins, pErr := pluginhost.Init(ctx, st, hostVer)
	if pErr != nil {
		logx.WithContext(ctx).Warnf("init plugin host failed: %v", pErr)
		cleanupPlugins = func(context.Context) {}
	}

	// 渠道监控后台循环
	monitorCtx, cancel := context.WithCancel(context.Background())
	service.StartMonitorLoop(monitorCtx)
	logx.WithContext(ctx).Infof("management store ready: path=%s stats=%+v", st.Path(), st.Stats())
	return func(cleanupCtx context.Context) {
		cancel()
		cleanupPlugins(cleanupCtx)
		_ = st.Close()
	}
}

func resolveHostVersion() string {
	for _, p := range []string{"version.txt", "/app/version.txt"} {
		if b, err := os.ReadFile(p); err == nil {
			if v := strings.TrimSpace(string(b)); v != "" {
				return v
			}
		}
	}
	return "release-v1.0.8"
}
