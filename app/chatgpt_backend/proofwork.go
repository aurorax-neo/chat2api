package chatgpt_backend

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"time"

	"chat2api/app/browserfp"
	"chat2api/app/fingerprint"
)

const (
	defaultPowScript  = "https://chatgpt.com/backend-api/sentinel/sdk.js"
	sentinelSDKScript = "https://chatgpt.com/sentinel/20260423af3c/sdk.js"
	powMaxAttempts    = 500000
	powFailPrefix     = "wQ8Lk5FbGpA2NcR9dShT6gYjU7VxZ4D"
)

var (
	scriptSrcRE = regexp.MustCompile(`<script\b[^>]*\bsrc=["']([^"']+)["']`)
	dataBuildRE = regexp.MustCompile(`(?:c/[^/]*/_|<html[^>]*data-build=["']([^"']*)["'])`)
)

type ProofWork struct {
	Difficulty string `json:"difficulty,omitempty"`
	Required   bool   `json:"required"`
	Seed       string `json:"seed,omitempty"`
	Ospt       string `json:"-"`
}

type Resources struct {
	ScriptSources []string
	DataBuild     string
}

func ParseResources(html string) Resources {
	resources := Resources{}
	for _, match := range scriptSrcRE.FindAllStringSubmatch(html, -1) {
		resources.ScriptSources = append(resources.ScriptSources, match[1])
		if resources.DataBuild == "" {
			if parts := strings.Split(match[1], "/"); len(parts) > 2 && parts[1] == "cdn" {
				// keep scanning
			}
		}
	}
	if m := dataBuildRE.FindStringSubmatch(html); len(m) > 1 && validBuildID(m[1]) {
		resources.DataBuild = m[1]
	}
	// fallback: try data-build attribute patterns already covered
	if resources.DataBuild == "" {
		if idx := strings.Index(html, `data-build="`); idx >= 0 {
			rest := html[idx+len(`data-build="`):]
			if end := strings.Index(rest, `"`); end > 0 && validBuildID(rest[:end]) {
				resources.DataBuild = rest[:end]
			}
		}
	}
	return resources
}

// validBuildID 只接受桌面端 40 位 hex data-build（unauth-mweb 页面的 "prod-..." 值不用于指纹）。
func validBuildID(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) != 40 {
		return false
	}
	for _, ch := range value {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

// pageLoadAt 模拟页面加载时刻：进程启动时固定，
// 保证同一进程所有 token 的 performance.timeOrigin 一致、performance.now() 递增
// （对齐浏览器同页面多次生成指纹的行为，避免每次请求 timeOrigin 漂移被识别为自动化）。
var pageLoadAt = time.Now().Add(-time.Duration(60+rand.Intn(600)) * time.Second)

// pagePerformanceNowMS 返回模拟的 performance.now()（毫秒，含小数）。
func pagePerformanceNowMS() float64 {
	return float64(time.Since(pageLoadAt).Nanoseconds()) / 1e6
}

func CalcProofToken(seed string, difficulty string, userAgent string, deviceID string, resources ...Resources) string {
	if seed == "" || difficulty == "" {
		return "gAAAAAB~S"
	}
	start := time.Now()
	rng := rand.New(rand.NewSource(start.UnixNano()))
	res := firstResource(resources)
	diffLen := len(difficulty)
	if diffLen > 8 {
		return "gAAAAAB" + powFailPrefix + base64.StdEncoding.EncodeToString([]byte(`"e"`)) + "~S"
	}
	initNonce := 0
	initElapsed := 0.0
	config := buildFingerprintConfig(userAgent, deviceID, res, rng, &initNonce, &initElapsed)
	for i := 0; i < powMaxAttempts; i++ {
		ms := float64(time.Since(start).Nanoseconds()) / 1e6
		if ms < 0 {
			ms = 0
		}
		// Math.round(performance.now() - t0)
		elapsed := float64(int64(ms + 0.5))
		config[3] = i
		config[9] = elapsed
		encoded := encodeConfig(config)
		hashResult := fnv1aHash(seed + encoded)
		if len(difficulty) > len(hashResult) {
			continue
		}
		if hashResult[:len(difficulty)] <= difficulty {
			return "gAAAAAB" + encoded + "~S"
		}
	}
	return "gAAAAAB" + powFailPrefix + base64.StdEncoding.EncodeToString([]byte(`"e"`)) + "~S"
}

// LegacyRequirementsToken 生成 sentinel prepare 的 p 字段指纹 token（gAAAAAC 前缀）。
// 对齐 SDK d(): [3]=1，[9]=performance.now()-t0（float32 精度），[14]=device_id。
func LegacyRequirementsToken(userAgent string, deviceID string, resources ...Resources) string {
	t0 := time.Now()
	rng := rand.New(rand.NewSource(t0.UnixNano()))
	config := buildFingerprintConfig(userAgent, deviceID, firstResource(resources), rng, nil, nil)
	config[3] = 1
	// 浏览器里 c() 需要枚举 document.scripts / Object.keys(window)，耗时 0.1~0.9ms；
	// Go 侧同样逻辑几乎为 0，补一个同量级基线和真实测量值，并以 float32 精度落地。
	base := 0.1 + rng.Float64()*0.8
	measured := float64(time.Since(t0).Microseconds()) / 1000.0
	config[9] = float64(float32(measured + base))
	return "gAAAAAC" + encodeConfig(config) + "~S"
}

// RequirementsTokenNonce2 生成 nonce=2 的 fingerprint token。
func RequirementsTokenNonce2(userAgent string, deviceID string, resources ...Resources) string {
	t0 := time.Now()
	rng := rand.New(rand.NewSource(t0.UnixNano()))
	config := buildFingerprintConfig(userAgent, deviceID, firstResource(resources), rng, nil, nil)
	config[3] = 2
	base := 0.1 + rng.Float64()*0.8
	measured := float64(time.Since(t0).Microseconds()) / 1000.0
	config[9] = float64(float32(measured + base))
	return "gAAAAAC" + encodeConfig(config) + "~S"
}

func firstResource(resources []Resources) Resources {
	if len(resources) > 0 {
		return resources[0]
	}
	return Resources{ScriptSources: []string{defaultPowScript}}
}

func buildFingerprintConfig(userAgent, deviceID string, resources Resources, rng *rand.Rand, nonce *int, elapsedMs *float64) []interface{} {
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	fp := browserfp.Get()
	if fp == nil {
		browserfp.Init()
		fp = browserfp.Get()
	}
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		ua = browserfp.UserAgents[0]
	}
	buildID := fp.BuildID
	if strings.TrimSpace(resources.DataBuild) != "" {
		buildID = strings.TrimSpace(resources.DataBuild)
	}
	if buildID == "" {
		buildID = browserfp.DefaultBuildID
	}

	timezone := strings.TrimSpace(fp.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	platform := strings.TrimSpace(fp.Platform)
	if platform == "" {
		platform = "Win32"
	}
	opts := fingerprint.Options{
		UserAgent:           ua,
		Languages:           strings.Split(browserfp.LanguageJoin(fp.Language), ","),
		Platform:            platform,
		ScreenWidth:         fp.ScreenWidth,
		ScreenHeight:        fp.ScreenHeight,
		HardwareConcurrency: fp.HardwareConcurrency,
		JSHeapSizeLimit:     fp.JSHeapSizeLimit,
		BuildID:             buildID,
		Timezone:            timezone,
		PerfNowMs:           pagePerformanceNowMS(),
		DeviceID:            strings.TrimSpace(deviceID),
		Rand:                rng,
	}
	// 若页面资源里有可用绝对 URL script，优先使用；否则沿用 browserfp 随机池。
	config := fingerprint.Build25(opts)
	if scripts := absoluteScriptSources(resources.ScriptSources); len(scripts) > 0 {
		config[5] = scripts[rng.Intn(len(scripts))]
	}

	nonceValue := 1
	if nonce != nil {
		nonceValue = *nonce
	}
	config[3] = nonceValue

	if elapsedMs != nil {
		config[9] = *elapsedMs
	}
	if strings.TrimSpace(deviceID) != "" {
		config[14] = strings.TrimSpace(deviceID)
	}
	return config
}

func encodeConfig(config []interface{}) string {
	data, err := json.Marshal(config)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(data)
}

func fnv1aHash(text string) string {
	const (
		fnvOffset = 2166136261
		fnvPrime  = 16777619
	)
	h := uint32(fnvOffset)
	for _, ch := range text {
		h ^= uint32(ch)
		h = imul32(h, fnvPrime)
	}
	h ^= h >> 16
	h = imul32(h, 2246822507)
	h ^= h >> 13
	h = imul32(h, 3266489909)
	h ^= h >> 16
	return fmt.Sprintf("%08x", h)
}

func imul32(a, b uint32) uint32 {
	return uint32(int32(a) * int32(b))
}

// absoluteScriptSources 过滤出完整的 https script 地址（首页 HTML 里的相对路径不用于指纹）。
func absoluteScriptSources(sources []string) []string {
	out := make([]string, 0, len(sources))
	for _, src := range sources {
		src = strings.TrimSpace(src)
		if strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") {
			out = append(out, src)
		}
	}
	return out
}
