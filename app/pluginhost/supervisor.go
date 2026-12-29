package pluginhost

import (
	"bufio"
	"chat2api/pkg/logx"
	"chat2api/pkg/pluginsdk"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	pluginLogRingSize     = 200
	pluginReadyTimeout    = 10 * time.Second
	pluginHealthInterval  = 30 * time.Second
	pluginMaxCrashIn60Sec = 5
)

var supervisorKillGrace = 5 * time.Second

var allowedHostEnvKeys = []string{
	"PATH", "HOME", "TMPDIR", "TZ",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
	"http_proxy", "https_proxy", "no_proxy",
	"CHAT2API_ALLOW_PRIVATE_URLS",
}

type ringLogBuffer struct {
	mu    sync.Mutex
	lines []string
	max   int
}

func newRingLogBuffer(max int) *ringLogBuffer {
	return &ringLogBuffer{
		lines: make([]string, 0, max),
		max:   max,
	}
}

func (b *ringLogBuffer) Append(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.lines) >= b.max {
		copy(b.lines, b.lines[1:])
		b.lines[len(b.lines)-1] = line
		return
	}
	b.lines = append(b.lines, line)
}

func (b *ringLogBuffer) Snapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.lines))
	copy(out, b.lines)
	return out
}

type managedProc struct {
	cmd      *exec.Cmd
	done     chan struct{}
	mu       sync.RWMutex
	waitErr  error
	termOnce sync.Once
}

func (mp *managedProc) Err() error {
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	return mp.waitErr
}

type processSupervisor struct {
	id          string
	binaryPath  string
	workDir     string
	dataDir     string
	hostVersion string
	onCrashStop func(errMsg string)

	mu         sync.RWMutex
	configJSON string
	addr       string
	token      string
	pid        int
	startedAt  time.Time
	running    bool
	lastError  string
	logs       *ringLogBuffer

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
	cmdMu    sync.Mutex
	curProc  *managedProc
}

func newProcessSupervisor(id, binaryPath, workDir, dataDir, configJSON, hostVersion string, onCrashStop func(string)) *processSupervisor {
	return &processSupervisor{
		id:          id,
		binaryPath:  binaryPath,
		workDir:     workDir,
		dataDir:     dataDir,
		configJSON:  configJSON,
		hostVersion: hostVersion,
		onCrashStop: onCrashStop,
		logs:        newRingLogBuffer(pluginLogRingSize),
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}
}

func (p *processSupervisor) Start(ctx context.Context) error {
	readyErrCh := make(chan error, 1)
	go p.runLoop(readyErrCh)

	select {
	case err := <-readyErrCh:
		if err != nil {
			p.Stop()
			return err
		}
		return nil
	case <-ctx.Done():
		p.Stop()
		return ctx.Err()
	}
}

func (p *processSupervisor) Stop() {
	p.stopOnce.Do(func() {
		close(p.stopCh)
		p.terminateCurrentCmd()
	})
	<-p.doneCh
}

func (p *processSupervisor) Endpoint() (baseURL string, token string, ok bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.running || p.addr == "" {
		return "", "", false
	}
	return "http://" + p.addr, p.token, true
}

func (p *processSupervisor) RuntimeStats() (pid int, startedAt time.Time, running bool, lastErr string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.pid, p.startedAt, p.running, p.lastError
}

func (p *processSupervisor) Logs() []string {
	return p.logs.Snapshot()
}

func (p *processSupervisor) buildSanitizedEnv(token, cfgJSON string) []string {
	env := make([]string, 0, len(allowedHostEnvKeys)+4)
	for _, k := range allowedHostEnvKeys {
		if val, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+val)
		}
	}
	env = append(env,
		pluginsdk.EnvPluginToken+"="+token,
		pluginsdk.EnvPluginDataDir+"="+p.dataDir,
		pluginsdk.EnvPluginConfig+"="+cfgJSON,
		pluginsdk.EnvPluginHostVersion+"="+p.hostVersion,
	)
	return env
}

func (p *processSupervisor) runLoop(firstReady chan<- error) {
	defer close(p.doneCh)
	firstAttempt := true
	var crashTimes []time.Time
	backoff := time.Second

	for {
		select {
		case <-p.stopCh:
			if firstAttempt {
				firstReady <- fmt.Errorf("plugin %s stopped before ready", p.id)
			}
			return
		default:
		}

		proc, startErr := p.spawnOnce()
		if startErr != nil {
			p.mu.Lock()
			p.running = false
			p.pid = 0
			p.addr = ""
			p.lastError = startErr.Error()
			p.mu.Unlock()
			p.logs.Append(fmt.Sprintf("[host] start failed: %v", startErr))
			if firstAttempt {
				firstReady <- startErr
				return
			}
		} else {
			backoff = time.Second
			if firstAttempt {
				firstAttempt = false
				firstReady <- nil
			}
			p.monitorUntilExit(proc)
		}

		select {
		case <-p.stopCh:
			p.mu.Lock()
			p.running = false
			p.pid = 0
			p.addr = ""
			p.mu.Unlock()
			return
		default:
		}

		now := time.Now()
		cutoff := now.Add(-60 * time.Second)
		filtered := crashTimes[:0]
		for _, ts := range crashTimes {
			if ts.After(cutoff) {
				filtered = append(filtered, ts)
			}
		}
		crashTimes = append(filtered, now)
		if len(crashTimes) >= pluginMaxCrashIn60Sec {
			msg := fmt.Sprintf("plugin %s crashed %d times within 60s, entering error state", p.id, len(crashTimes))
			p.logs.Append("[host] " + msg)
			p.mu.Lock()
			p.running = false
			p.pid = 0
			p.addr = ""
			p.lastError = msg
			p.mu.Unlock()
			if p.onCrashStop != nil {
				p.onCrashStop(msg)
			}
			return
		}

		timer := time.NewTimer(backoff)
		select {
		case <-p.stopCh:
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < 16*time.Second {
			backoff *= 2
		}
	}
}

func (p *processSupervisor) spawnOnce() (*managedProc, error) {
	_ = os.MkdirAll(p.dataDir, 0755)
	tok := randomHex(32)
	p.mu.RLock()
	cfgJSON := p.configJSON
	p.mu.RUnlock()

	cmd := exec.Command(p.binaryPath)
	cmd.Dir = p.workDir
	cmd.Env = p.buildSanitizedEnv(tok, cfgJSON)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("exec %s failed: %w", filepath.Base(p.binaryPath), err)
	}

	proc := &managedProc{
		cmd:  cmd,
		done: make(chan struct{}),
	}
	p.cmdMu.Lock()
	p.curProc = proc
	p.cmdMu.Unlock()

	readyCh := make(chan string, 1)
	go p.consumeStream(stdoutPipe, "stdout", readyCh)
	go p.consumeStream(stderrPipe, "stderr", nil)

	// 单一 cmd.Wait() 回收协程，避免与 cmd.Process.Wait() 并发竞争产生 ECHILD
	go func() {
		werr := cmd.Wait()
		proc.mu.Lock()
		proc.waitErr = werr
		proc.mu.Unlock()
		close(proc.done)
	}()

	var addr string
	timer := time.NewTimer(pluginReadyTimeout)
	defer timer.Stop()
	select {
	case addr = <-readyCh:
	case <-proc.done:
		return nil, fmt.Errorf("plugin exited before handshake: %v", proc.Err())
	case <-p.stopCh:
		p.terminateProc(proc)
		return nil, fmt.Errorf("plugin stopped during handshake")
	case <-timer.C:
		p.terminateProc(proc)
		return nil, fmt.Errorf("plugin readiness handshake timed out after %s", pluginReadyTimeout)
	}

	host, port, splitErr := net.SplitHostPort(addr)
	if splitErr != nil || port == "" || port == "0" {
		p.terminateProc(proc)
		return nil, fmt.Errorf("invalid plugin readiness listen addr %q", addr)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		p.terminateProc(proc)
		return nil, fmt.Errorf("plugin readiness listen addr %q must be a loopback IP", addr)
	}

	if err := checkPluginHealth("http://"+addr, tok); err != nil {
		p.terminateProc(proc)
		return nil, fmt.Errorf("plugin initial health check failed: %w", err)
	}

	p.mu.Lock()
	p.addr = addr
	p.token = tok
	p.pid = cmd.Process.Pid
	p.startedAt = time.Now()
	p.running = true
	p.lastError = ""
	p.mu.Unlock()
	logx.WithContext(context.Background()).Infof("plugin %s ready: pid=%d addr=%s", p.id, cmd.Process.Pid, addr)
	return proc, nil
}

func (p *processSupervisor) monitorUntilExit(proc *managedProc) {
	ticker := time.NewTicker(pluginHealthInterval)
	defer ticker.Stop()
	failures := 0

	for {
		select {
		case <-p.stopCh:
			p.terminateProc(proc)
			return
		case <-proc.done:
			waitErr := proc.Err()
			p.mu.Lock()
			p.running = false
			p.pid = 0
			p.addr = ""
			if waitErr != nil {
				p.lastError = waitErr.Error()
			}
			p.mu.Unlock()
			p.logs.Append(fmt.Sprintf("[host] process exited: %v", waitErr))
			return
		case <-ticker.C:
			baseURL, tok, ok := p.Endpoint()
			if !ok {
				continue
			}
			if err := checkPluginHealth(baseURL, tok); err != nil {
				failures++
				p.logs.Append(fmt.Sprintf("[host] health check failed (%d/3): %v", failures, err))
				if failures >= 3 {
					p.terminateProc(proc)
				}
			} else {
				failures = 0
			}
		}
	}
}

func (p *processSupervisor) consumeStream(r io.Reader, tag string, readyCh chan<- string) {
	br := bufio.NewReader(r)
	sentReady := false
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if !sentReady && readyCh != nil && strings.HasPrefix(trimmed, pluginsdk.ReadyPrefix) {
				var payload pluginsdk.ReadyPayload
				if jerr := json.Unmarshal([]byte(strings.TrimPrefix(trimmed, pluginsdk.ReadyPrefix)), &payload); jerr == nil && strings.TrimSpace(payload.Addr) != "" {
					sentReady = true
					readyCh <- strings.TrimSpace(payload.Addr)
				}
			} else if trimmed != "" {
				p.logs.Append(fmt.Sprintf("[%s] %s", tag, trimmed))
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *processSupervisor) terminateCurrentCmd() {
	p.cmdMu.Lock()
	proc := p.curProc
	p.cmdMu.Unlock()
	if proc != nil {
		p.terminateProc(proc)
	}
}

func (p *processSupervisor) terminateProc(proc *managedProc) {
	if proc == nil || proc.cmd == nil || proc.cmd.Process == nil {
		return
	}
	proc.termOnce.Do(func() {
		_ = proc.cmd.Process.Signal(syscall.SIGTERM)
	})
	select {
	case <-proc.done:
	case <-time.After(supervisorKillGrace):
		_ = proc.cmd.Process.Kill()
		<-proc.done
	}
}

func checkPluginHealth(baseURL, token string) error {
	return checkPluginHealthWithClient(http.DefaultClient, baseURL, token)
}

func checkPluginHealthWithClient(cli *http.Client, baseURL, token string) error {
	if cli == nil {
		cli = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/v1/plugin/health", nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health status=%d", resp.StatusCode)
	}
	return nil
}
