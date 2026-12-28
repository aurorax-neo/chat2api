package browserfp

import (
	crand "crypto/rand"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── Language ──────────────────────────────────────────────────────────────

// Language 浏览器语言条目。
type Language struct {
	Code     string // "en-US"
	JoinList string // "en-US,en"
}

// Slice 返回 [][]string 的 []string 形式。
func (l Language) Slice() []string { return strings.Split(l.JoinList, ",") }

// LanguageJoin 返回 code 对应的 languagesJoin 字符串。
func LanguageJoin(code string) string {
	for _, l := range Languages {
		if l.Code == code {
			return l.JoinList
		}
	}
	return code + ",en"
}

// LanguageSlices 所有 Language 的 [][]string 形式。
func LanguageSlices() [][]string {
	out := make([][]string, len(Languages))
	for i, l := range Languages {
		out[i] = l.Slice()
	}
	return out
}

// ─── 通用数据池 ──────────────────────────────────────────────────────────

// UserAgents 真实 Chrome UA 池。
var UserAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
}

// Languages 浏览器 navigator.languages 组合。
var Languages = []Language{
	{"zh-CN", "zh-CN,en-US,zh,en"},
	{"en-US", "en-US,en"},
}

// Platforms 浏览器 navigator.platform 值。
var Platforms = []string{"Win32"}

// DocumentKeys document 上 own-enumerable 属性名池。
var DocumentKeys = []string{
	"_reactListening8in7sfyhjvp", "_reactListeningo743lnnpvdg",
	"_reactContainer$5pyziap1brc", "__reactContainer$b63yiita51i",
	"location", "cookie", "referrer", "currentScript", "body", "head", "documentElement",
}

// WindowKeys window 全局属性名池。
var WindowKeys = []string{
	"onchange", "onclick", "onload", "onerror", "onresize",
	"onmouseover", "onmouseout", "onfocus", "onblur", "onscroll",
	"onkeydown", "onkeyup", "onkeypress",
	"requestIdleCallback", "requestAnimationFrame", "setTimeout",
	"fetch", "console", "Promise", "Map", "Set", "WeakMap", "WeakSet",
	"crypto", "performance", "navigator", "document", "location", "history",
	"localStorage", "sessionStorage", "indexedDB",
	"Image", "XMLHttpRequest", "FormData", "Headers", "Request", "Response",
	"alert", "confirm", "prompt", "close", "focus", "blur",
	"addEventListener", "removeEventListener", "dispatchEvent",
	"scrollTo", "scrollBy", "scroll", "matchMedia", "getComputedStyle",
	"getSelection", "find", "stop", "open", "print", "captureEvents",
	"releaseEvents", "queueMicrotask", "reportError", "structuredClone",
	"isSecureContext", "crossOriginIsolated", "originAgentCluster",
	"speechSynthesis", "MediaSource", "Blob", "File", "FileReader",
	"Atomics", "SharedArrayBuffer", "WebAssembly", "BigInt", "Symbol", "Proxy",
}

// NavigatorProbes "X in navigator" 探测格式。
var NavigatorProbes = []string{
	"windowControlsOverlay−[object WindowControlsOverlay]",
	"geolocation−[object Geolocation]",
	"clipboard−[object Clipboard]",
	"mediaDevices−[object MediaDevices]",
	"permissions−[object Permissions]",
	"bluetooth−[object Bluetooth]",
	"usb−[object USB]",
	"serial−[object Serial]",
	"hid−[object HID]",
	"presentation−[object Presentation]",
	"credentials−[object CredentialsContainer]",
}

// ScriptURLs sentinel SDK 脚本 URL 池。
// 浏览器中 hPt(Array.from(document.scripts).map(e=>e?.src).filter(e=>e))
// 会随机选一个 script URL。
var ScriptURLs = []string{
	"https://chatgpt.com/cdn-cgi/challenge-platform/scripts/jsd/api.js?onload=jsdOnload",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/router-entry-5b53ba630d75598160e3dd0541cbb754f405e6ac739b3f442adee03b86d8078d.js",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/344106.56e833f13b.js",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/602065.4d39962d0a.js",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/405789.12b9fdf2c6.js",
}

// DefaultBuildID 当前 chatgpt.com 的 data-build 属性（2026-12-25 实测，运行时优先用首页解析到的值）。
const DefaultBuildID = "8b7214a92b285da4c9362be7b4659b194ee79743"

// AppVersion 前端版本号（oai-client-version / 遥测 version，2026-12-25 实测）。
const AppVersion = "26.1224.91201"

// VendorForPlatform 返回给定平台的 navigator.vendor 值。
func VendorForPlatform(platform string) string {
	if platform == "MacIntel" {
		return "Apple Computer, Inc."
	}
	return "Google Inc."
}

// ─── Profile ──────────────────────────────────────────────────────────────

// Profile 浏览器指纹配置。
type Profile struct {
	WebGLUnmaskedRenderer string
	WebGLUnmaskedVendor   string
	Language              string
	BuildID               string
	Platform              string
	Timezone              string
	ScreenWidth           int
	ScreenHeight          int
	ScreenAvailHeight     int
	ScreenColorDepth      int
	HardwareConcurrency   int
	DeviceMemory          int
	JSHeapSizeLimit       int64
	NetworkDownlink       float64
	NetworkRTT            int
	TimezoneOffset        int
	DevicePixelRatio      float64
}

// ─── 全局单例 ──────────────────────────────────────────────────────────────

var current *Profile

// Init 启动时调用一次，生成全局唯一的 Profile。
func Init() { current = Generate(nil) }

// Get 返回全局唯一的 Profile。
func Get() *Profile {
	if current == nil {
		Init()
	}
	return current
}

// Generate 从真实数据池中随机生成 Profile。
func Generate(rng *rand.Rand) *Profile {
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}

	// 对齐 2026-12 Codex WebView 抓包画像：Win32 + zh-CN + Asia/Shanghai。
	lang := Languages[0]
	platform := "Win32"
	sr := codexScreenResolutions[rng.Intn(len(codexScreenResolutions))]
	sw, sh := sr[0], sr[1]

	vendorIdx := rng.Intn(len(webglUnmaskedVendors))

	return &Profile{
		WebGLUnmaskedVendor:   webglUnmaskedVendors[vendorIdx],
		WebGLUnmaskedRenderer: webglUnmaskedRenderersMap[vendorIdx][rng.Intn(len(webglUnmaskedRenderersMap[vendorIdx]))],

		Language: lang.Code,
		BuildID:  DefaultBuildID,
		Platform: platform,
		Timezone: "Asia/Shanghai",

		ScreenWidth:       sw,
		ScreenHeight:      sh,
		ScreenAvailHeight: sh - 40,
		ScreenColorDepth:  24,

		HardwareConcurrency: pickInt(rng, []int{12, 8, 16, 24}),
		DeviceMemory:        pickInt(rng, []int{8, 4}),
		JSHeapSizeLimit:     pickInt64(rng, []int64{4_395_630_592, 4_294_967_296, 2_147_483_648}),

		NetworkDownlink: 10,
		NetworkRTT:      50,

		DevicePixelRatio: 1,

		TimezoneOffset: -480,
	}
}

var codexScreenResolutions = [][2]int{
	{1920, 1080},
	{2560, 1440},
	{1536, 864},
	{1366, 768},
}

// ─── 内部辅助 ──────────────────────────────────────────────────────────────

func pickStr(rng *rand.Rand, opts []string) string { return opts[rng.Intn(len(opts))] }
func pickInt(rng *rand.Rand, opts []int) int       { return opts[rng.Intn(len(opts))] }
func pickInt64(rng *rand.Rand, opts []int64) int64 { return opts[rng.Intn(len(opts))] }

// ─── 遥测会话 (oai-client-session) ─────────────────────────────────────────

var (
	clientSessionOnce sync.Once
	clientSessionID   string
	clientSessionTS   int64
)

// ClientSessionHeaderValue 返回 oai-client-session 头所需 JSON（进程级稳定）。
func ClientSessionHeaderValue() string {
	clientSessionOnce.Do(func() {
		clientSessionID = randomUUID()
		clientSessionTS = time.Now().UnixMilli()
	})
	return `{"client_session_id":"` + clientSessionID + `","client_session_start_ts":` + strconv.FormatInt(clientSessionTS, 10) + `}`
}

// BrowserInstanceID 返回 browser_context.instance_id（进程级稳定）。
func BrowserInstanceID() string {
	browserInstanceOnce.Do(func() {
		browserInstanceID = randomUUID()
	})
	return browserInstanceID
}

var (
	browserInstanceOnce sync.Once
	browserInstanceID   string
)

func randomUUID() string {
	var b [16]byte
	_, _ = crand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
