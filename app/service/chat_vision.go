package service

import (
	"bytes"
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/types/chat"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aurorax-neo/tls_client_httpi"
)

type uploadedImage struct {
	FileID   string
	FileName string
	FileSize int
	MimeType string
	Width    int
	Height   int
}

func prepareChatVisionInputs(backend *chatgpt_backend.Client, req *chat.Request) error {
	latestUserIndex := latestUserMessageIndex(req.Messages)
	for i := range req.Messages {
		message := &req.Messages[i]
		if message.Content.ContentType != "multimodal_text" {
			continue
		}
		parts := make([]interface{}, 0, len(message.Content.Parts))
		attachments := make([]chat.Attachment, 0)
		for _, part := range message.Content.Parts {
			imageValue := chatInputImageValue(part)
			if imageValue == "" {
				parts = append(parts, part)
				continue
			}
			if i != latestUserIndex {
				if text, ok := part.(string); ok && strings.TrimSpace(text) != "" {
					parts = append(parts, text)
				}
				continue
			}
			if pointer := existingImageAssetPointer(imageValue); pointer != "" {
				parts = append(parts, map[string]interface{}{
					"content_type":  "image_asset_pointer",
					"asset_pointer": pointer,
				})
				continue
			}
			if backend.AccAuth == "" {
				return fmt.Errorf("authenticated upstream account required for image input")
			}
			uploaded, err := uploadChatImage(backend, imageValue, fmt.Sprintf("image_%d.png", len(attachments)+1))
			if err != nil {
				return err
			}
			parts = append(parts, map[string]interface{}{
				"content_type":  "image_asset_pointer",
				"asset_pointer": fmt.Sprintf("file-service://%s", uploaded.FileID),
				"width":         uploaded.Width,
				"height":        uploaded.Height,
				"size_bytes":    uploaded.FileSize,
			})
			attachments = append(attachments, chat.Attachment{
				ID:       uploaded.FileID,
				MimeType: uploaded.MimeType,
				Name:     uploaded.FileName,
				Size:     uploaded.FileSize,
				Width:    uploaded.Width,
				Height:   uploaded.Height,
			})
		}
		message.Content.Parts = parts
		if len(attachments) > 0 {
			if message.Metadata == nil {
				message.Metadata = map[string]interface{}{}
			}
			message.Metadata["attachments"] = attachments
		}
	}
	return nil
}

func latestUserMessageIndex(messages []chat.Message) int {
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(messages[i].Author.Role) == "user" {
			return i
		}
	}
	return len(messages) - 1
}

func chatInputImageValue(part interface{}) string {
	item, ok := part.(map[string]interface{})
	if !ok {
		return ""
	}
	if pointer := existingImageAssetPointer(responseStringValue(item["asset_pointer"], "")); pointer != "" {
		return pointer
	}
	partType := strings.TrimSpace(responseStringValue(item["type"], ""))
	contentType := strings.TrimSpace(responseStringValue(item["content_type"], ""))
	if partType != "input_image" && partType != "image" && partType != "image_url" && contentType != "image_asset_pointer" && item["image_url"] == nil {
		return ""
	}
	return responseImageValue(item)
}

func existingImageAssetPointer(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "file-service://") || strings.HasPrefix(value, "sediment://") {
		return value
	}
	return ""
}

func uploadChatImage(backend *chatgpt_backend.Client, value string, fileName string) (uploadedImage, error) {
	accountProxy := ""
	if backend != nil {
		accountProxy = strings.TrimSpace(backend.ProxyURL)
	}
	data, mimeType, resolvedName, err := decodeInputImageWithProxy(value, fileName, accountProxy)
	if err != nil {
		return uploadedImage{}, err
	}
	width, height, err := imageSize(data)
	if err != nil {
		return uploadedImage{}, err
	}
	path := "/backend-api/files"
	metaReq := map[string]interface{}{
		"file_name": resolvedName,
		"file_size": len(data),
		"use_case":  "multimodal",
		"width":     width,
		"height":    height,
	}
	metaBody, _ := json.Marshal(metaReq)
	headers, cookies := backend.Headers(backend.BaseURL + path)
	headers.Set("accept", "application/json")
	headers.Set("content-type", "application/json")
	resp, err := backend.HTTP.Request(tls_client_httpi.POST, backend.BaseURL+path, headers, cookies, bytes.NewReader(metaBody))
	if err != nil {
		return uploadedImage{}, err
	}
	defer resp.Body.Close()
	if !isHTTPSuccess(resp.StatusCode) {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return uploadedImage{}, fmt.Errorf("image upload init failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	var meta struct {
		UploadURL string `json:"upload_url"`
		FileID    string `json:"file_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return uploadedImage{}, err
	}
	if meta.UploadURL == "" || meta.FileID == "" {
		return uploadedImage{}, fmt.Errorf("image upload init returned incomplete metadata")
	}
	putHeaders := tls_client_httpi.Headers{}
	putHeaders.Set("content-type", mimeType)
	putHeaders.Set("x-ms-blob-type", "BlockBlob")
	putHeaders.Set("x-ms-version", "2020-04-08")
	putHeaders.Set("origin", backend.BaseURL)
	putHeaders.Set("referer", backend.BaseURL+"/")
	putHeaders.Set("user-agent", backend.UserAgent)
	putHeaders.Set("accept", "application/json, text/plain, */*")
	putHeaders.Set("accept-language", "en-US,en;q=0.8")
	putResp, err := backend.HTTP.Request(tls_client_httpi.PUT, meta.UploadURL, putHeaders, nil, bytes.NewReader(data))
	if err != nil {
		return uploadedImage{}, err
	}
	defer putResp.Body.Close()
	if !isHTTPSuccess(putResp.StatusCode) {
		body, _ := io.ReadAll(io.LimitReader(putResp.Body, 4096))
		return uploadedImage{}, fmt.Errorf("image upload failed: status=%d body=%s", putResp.StatusCode, string(body))
	}
	finishPath := fmt.Sprintf("/backend-api/files/%s/uploaded", meta.FileID)
	finishHeaders, finishCookies := backend.Headers(backend.BaseURL + finishPath)
	finishHeaders.Set("accept", "application/json")
	finishHeaders.Set("content-type", "application/json")
	finishResp, err := backend.HTTP.Request(tls_client_httpi.POST, backend.BaseURL+finishPath, finishHeaders, finishCookies, bytes.NewBufferString("{}"))
	if err != nil {
		return uploadedImage{}, err
	}
	defer finishResp.Body.Close()
	if !isHTTPSuccess(finishResp.StatusCode) {
		body, _ := io.ReadAll(io.LimitReader(finishResp.Body, 4096))
		return uploadedImage{}, fmt.Errorf("image upload finalize failed: status=%d body=%s", finishResp.StatusCode, string(body))
	}
	return uploadedImage{FileID: meta.FileID, FileName: resolvedName, FileSize: len(data), MimeType: mimeType, Width: width, Height: height}, nil
}

const maxInputImageBytes = 20 << 20

func decodeInputImage(value string, fallbackName string) ([]byte, string, string, error) {
	return decodeInputImageWithProxy(value, fallbackName, "")
}

func decodeInputImageWithProxy(value string, fallbackName string, accountProxy string) ([]byte, string, string, error) {
	value = strings.TrimSpace(value)
	fileName := fallbackName
	mimeType := "image/png"
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		proxyURL := strings.TrimSpace(accountProxy)
		if proxyURL == "" {
			proxyURL = strings.TrimSpace(conf.GetApp().Proxy)
		}
		cli, err := common.NewSafeHTTPClient(15*time.Second, proxyURL)
		if err != nil {
			return nil, "", "", fmt.Errorf("image download client failed: %w", err)
		}
		resp, err := cli.Get(value)
		if err != nil {
			return nil, "", "", fmt.Errorf("fetch image url failed: %w", err)
		}
		defer resp.Body.Close()
		if !isHTTPSuccess(resp.StatusCode) {
			return nil, "", "", fmt.Errorf("fetch image url returned status %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxInputImageBytes+1))
		if err != nil {
			return nil, "", "", fmt.Errorf("read image url failed: %w", err)
		}
		if len(data) > maxInputImageBytes {
			return nil, "", "", fmt.Errorf("image exceeds %d MB limit", maxInputImageBytes>>20)
		}
		ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
		if ct == "" || ct == "application/octet-stream" {
			ct = http.DetectContentType(data)
		}
		if !strings.HasPrefix(ct, "image/") {
			return nil, "", "", fmt.Errorf("remote URL did not return an image (content-type: %s)", ct)
		}
		return data, normalizeImageMime(ct), fileName, nil
	}
	payload := value
	if strings.HasPrefix(value, "data:") {
		header, body, ok := strings.Cut(value, ",")
		if !ok {
			return nil, "", "", fmt.Errorf("invalid image data url")
		}
		payload = body
		mimeType = strings.TrimPrefix(strings.Split(strings.TrimPrefix(header, "data:"), ";")[0], " ")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, "", "", fmt.Errorf("invalid base64 image data: %w", err)
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	return data, normalizeImageMime(mimeType), fileName, nil
}

func imageSize(data []byte) (int, int, error) {
	if w, h, ok := parseWebPImageSize(data); ok {
		return w, h, nil
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("decode image size failed: %w", err)
	}
	return config.Width, config.Height, nil
}

// parseWebPImageSize 解析 RIFF/WEBP 容器中的 VP8 / VP8L / VP8X 宽高头，避免额外引入外部图像解码依赖。
func parseWebPImageSize(data []byte) (int, int, bool) {
	if len(data) < 25 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8X":
		if len(data) < 30 {
			return 0, 0, false
		}
		w := 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
		h := 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
		return w, h, w > 0 && h > 0
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2f {
			return 0, 0, false
		}
		bits := uint32(data[21]) | uint32(data[22])<<8 | uint32(data[23])<<16 | uint32(data[24])<<24
		w := int(bits&0x3FFF) + 1
		h := int((bits>>14)&0x3FFF) + 1
		return w, h, w > 0 && h > 0
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, false
		}
		w := int(uint16(data[26])|uint16(data[27])<<8) & 0x3FFF
		h := int(uint16(data[28])|uint16(data[29])<<8) & 0x3FFF
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}

func normalizeImageMime(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	if mimeType == "image/jpg" {
		return "image/jpeg"
	}
	if strings.HasPrefix(mimeType, "image/") {
		return mimeType
	}
	return "image/png"
}

func isHTTPSuccess(status int) bool {
	return status >= 200 && status < 300
}
