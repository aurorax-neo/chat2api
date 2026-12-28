package chat

import (
	"encoding/json"
	"time"
)

type Author struct {
	Metadata map[string]interface{} `json:"metadata"`
	Name     interface{}            `json:"name"`
	Role     string                 `json:"role"`
}

type Content struct {
	ContentType string        `json:"content_type"`
	Parts       []interface{} `json:"parts"`
}

type Attachment struct {
	ID       string `json:"id"`
	MimeType string `json:"mimeType"`
	Name     string `json:"name"`
	Size     int    `json:"size"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

type Message struct {
	Id       string                 `json:"id"`
	Author   Author                 `json:"author"`
	Content  Content                `json:"content"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// MarshalJSON 按 2026-12 /f/conversation 线上消息结构补齐默认字段。
// messages[] 线上结构:
//
//	{author:{metadata,name,role}, channel:null, content, create_time, end_turn:null,
//	 id, metadata, recipient:"all", status:"finished_successfully", update_time:null, weight:1}
func (m Message) MarshalJSON() ([]byte, error) {
	author := m.Author
	if author.Metadata == nil {
		author.Metadata = map[string]interface{}{}
	}
	metadata := m.Metadata
	if metadata == nil {
		metadata = map[string]interface{}{}
	} else {
		cp := make(map[string]interface{}, len(metadata)+1)
		for k, v := range metadata {
			cp[k] = v
		}
		metadata = cp
	}
	if author.Role == "user" {
		if _, ok := metadata["automation_creation_attribution"]; !ok {
			metadata["automation_creation_attribution"] = map[string]string{
				"origin":  "conversation",
				"flow_id": m.Id,
			}
		}
	}
	createTime := float64(time.Now().UnixMilli()) / 1000.0
	return json.Marshal(struct {
		Author     Author                 `json:"author"`
		Channel    interface{}            `json:"channel"`
		Content    Content                `json:"content"`
		CreateTime float64                `json:"create_time"`
		EndTurn    interface{}            `json:"end_turn"`
		ID         string                 `json:"id"`
		Metadata   map[string]interface{} `json:"metadata"`
		Recipient  string                 `json:"recipient"`
		Status     string                 `json:"status"`
		UpdateTime interface{}            `json:"update_time"`
		Weight     float64                `json:"weight"`
	}{
		Author:     author,
		Channel:    nil,
		Content:    m.Content,
		CreateTime: createTime,
		EndTurn:    nil,
		ID:         m.Id,
		Metadata:   metadata,
		Recipient:  "all",
		Status:     "finished_successfully",
		UpdateTime: nil,
		Weight:     1,
	})
}

type ConversationMode struct {
	Kind string `json:"kind"`
}

type ClientContextualInfo struct {
	IsDarkMode                      bool     `json:"is_dark_mode"`
	TimeSinceLoaded                 int      `json:"time_since_loaded"`
	PageHeight                      int      `json:"page_height"`
	PageWidth                       int      `json:"page_width"`
	PixelRatio                      float64  `json:"pixel_ratio"`
	ScreenHeight                    int      `json:"screen_height"`
	ScreenWidth                     int      `json:"screen_width"`
	AppName                         string   `json:"app_name"`
	AppSurface                      string   `json:"app_surface,omitempty"`
	SupportsPreciseLocationDeferral bool     `json:"supports_precise_location_deferral,omitempty"`
	HasWebPushCapabilities          bool     `json:"has_web_push_capabilities,omitempty"`
	SupportedBeaconActions          []string `json:"supported_beacon_actions,omitempty"`
	WebPushNotificationPermission   string   `json:"web_push_notification_permission,omitempty"`
}

// Request 对应 POST /backend-api/f/conversation 的线上请求体（2026-12 chatgpt.com build）。
type Request struct {
	Action                  string               `json:"action"`
	Messages                []Message            `json:"messages"`
	ConversationId          string               `json:"conversation_id,omitempty"`
	ParentMessageId         string               `json:"parent_message_id"`
	Model                   string               `json:"model"`
	ClientPrepareState      string               `json:"client_prepare_state,omitempty"`
	Timezone                string               `json:"timezone"`
	TimeZoneOffsetMin       int                  `json:"timezone_offset_min"`
	TurnAttribution         map[string]string    `json:"turn_attribution,omitempty"`
	IsDoNotRemember         bool                 `json:"is_do_not_remember"`
	ClientContextualInfo    ClientContextualInfo `json:"client_contextual_info,omitempty"`
	SystemHints             []string             `json:"system_hints,omitempty"`
	SupportedEncodings      []string             `json:"supported_encodings,omitempty"`
	BrowserContext          map[string]string    `json:"browser_context,omitempty"`
	GenuiStateSnapshots     []interface{}        `json:"genui_state_snapshots"`
	SupportsBazaarBottom    bool                 `json:"supports_bazaar_bottom_staging"`
	SupportsBazaarAdFollows bool                 `json:"supports_bazaar_ad_follow_ups"`

	// 以下字段仅内部逻辑使用，不进入线路请求体（旧版线上字段已在 2026-12 build 移除）。
	ThinkingEffort         string           `json:"-"`
	HistoryAndTrainingOff  bool             `json:"-"`
	EnableMessageFollowups bool             `json:"-"`
	SupportsBuffering      bool             `json:"-"`
	ForceUseSse            bool             `json:"-"`
	FaceUseSse             bool             `json:"-"`
	ForceParagen           bool             `json:"-"`
	ForceParagenModelSlug  string           `json:"-"`
	ForceRateLimit         bool             `json:"-"`
	ResetRateLimits        bool             `json:"-"`
	VariantPurpose         string           `json:"-"`
	ConversationMode       ConversationMode `json:"-"`
	WebsocketRequestId     string           `json:"-"`
	Suggestions            []string         `json:"-"`
}
