package service

import (
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/platform"
	"chat2api/app/pluginhost"
	"chat2api/app/store"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func requirePluginHost(c *gin.Context) *pluginhost.Manager {
	mgr := pluginhost.Get()
	if mgr == nil {
		RespError(c, http.StatusServiceUnavailable, "plugin host manager is unavailable")
		return nil
	}
	return mgr
}

func respPluginHostError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	var valErr *pluginhost.ValidationError
	var notFoundErr *pluginhost.NotFoundError
	var conflictErr *pluginhost.ConflictError
	switch {
	case errors.As(err, &valErr), errors.Is(err, store.ErrInvalidInput):
		RespError(c, http.StatusBadRequest, err.Error())
	case errors.As(err, &notFoundErr), errors.Is(err, store.ErrNotFound):
		RespError(c, http.StatusNotFound, err.Error())
	case errors.As(err, &conflictErr), errors.Is(err, store.ErrConflict):
		RespError(c, http.StatusConflict, err.Error())
	default:
		RespError(c, http.StatusBadGateway, err.Error())
	}
}

func V1AdminListPlugins(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	RespSuccess(c, mgr.ListViews())
}

func V1AdminInstallPluginUpload(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	if err := c.Request.ParseMultipartForm(pluginhost.MaxPluginArchiveBytes + (2 << 20)); err != nil {
		RespError(c, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
		return
	}
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		RespError(c, http.StatusBadRequest, "plugin .zip file field 'file' is required")
		return
	}
	f, err := fh.Open()
	if err != nil {
		RespError(c, http.StatusBadRequest, "open uploaded file failed: "+err.Error())
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, pluginhost.MaxPluginArchiveBytes+1))
	if err != nil {
		RespError(c, http.StatusBadRequest, "read uploaded file failed: "+err.Error())
		return
	}
	if len(data) > pluginhost.MaxPluginArchiveBytes {
		RespError(c, http.StatusBadRequest, fmt.Sprintf("plugin archive exceeds %d MB limit", pluginhost.MaxPluginArchiveBytes>>20))
		return
	}
	shaHex := strings.TrimSpace(c.PostForm("sha256"))
	enable := true
	if rawEnable := strings.ToLower(strings.TrimSpace(c.PostForm("enable"))); rawEnable == "false" || rawEnable == "0" {
		enable = false
	}

	view, err := mgr.InstallFromZip(c.Request.Context(), data, "upload", shaHex, enable)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.install_upload", view.ID, fmt.Sprintf("kind=%s version=%s enabled=%v", view.Kind, view.Version, view.Enabled))
	RespSuccess(c, view)
}

func V1AdminInstallPluginURL(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	var req struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
		Enable *bool  `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	enable := true
	if req.Enable != nil {
		enable = *req.Enable
	}
	view, err := mgr.InstallFromURL(c.Request.Context(), req.URL, req.SHA256, enable)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.install_url", view.ID, fmt.Sprintf("kind=%s version=%s url=%s", view.Kind, view.Version, common.RedactURLForLog(req.URL)))
	RespSuccess(c, view)
}

func V1AdminInstallPluginRemote(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	var req struct {
		EndpointURL string `json:"endpoint_url"`
		AuthToken   string `json:"auth_token"`
		Enable      *bool  `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	enable := true
	if req.Enable != nil {
		enable = *req.Enable
	}
	view, err := mgr.InstallRemote(c.Request.Context(), req.EndpointURL, req.AuthToken, enable)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.install_remote", view.ID, fmt.Sprintf("kind=%s endpoint=%s", view.Kind, common.RedactURLForLog(view.EndpointURL)))
	RespSuccess(c, view)
}

func V1AdminEnablePlugin(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	view, err := mgr.Enable(c.Request.Context(), id)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.enable", view.ID, fmt.Sprintf("status=%s pid=%d", view.Status, view.PID))
	RespSuccess(c, view)
}

func V1AdminDisablePlugin(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	view, err := mgr.Disable(c.Request.Context(), id)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.disable", view.ID, "")
	RespSuccess(c, view)
}

func V1AdminReloadPlugin(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	view, err := mgr.Reload(c.Request.Context(), id)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.reload", view.ID, fmt.Sprintf("status=%s pid=%d", view.Status, view.PID))
	RespSuccess(c, view)
}

func V1AdminUpdatePluginConfig(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var raw map[string]any
	if err := c.ShouldBindJSON(&raw); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	cfgMap := raw
	if nested, ok := raw["config"].(map[string]any); ok && len(raw) == 1 {
		cfgMap = nested
	}
	view, err := mgr.UpdateConfig(c.Request.Context(), id, cfgMap)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.config", view.ID, fmt.Sprintf("fields=%d", len(cfgMap)))
	RespSuccess(c, view)
}

func V1AdminGetPluginLogs(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	lines, err := mgr.Logs(id)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	RespSuccess(c, gin.H{
		"id":    id,
		"lines": lines,
	})
}

func V1AdminUninstallPlugin(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var kind string
	if v, err := mgr.GetView(id); err == nil && v != nil {
		kind = v.Kind
	}
	if err := mgr.Uninstall(c.Request.Context(), id); err != nil {
		respPluginHostError(c, err)
		return
	}
	if kind != "" {
		InvalidatePluginModelsCache(kind)
	}
	recordAdminAudit(c, "plugin.uninstall", id, "")
	RespSuccess(c, gin.H{"deleted": true, "id": id})
}

func V1AdminListPluginStore(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	refresh := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")
	items, storeURL, err := mgr.ListStore(c.Request.Context(), refresh)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	RespSuccess(c, gin.H{
		"store_url": storeURL,
		"items":     items,
	})
}

func V1AdminInstallStorePlugin(c *gin.Context) {
	mgr := requirePluginHost(c)
	if mgr == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	view, err := mgr.InstallFromStore(c.Request.Context(), id)
	if err != nil {
		respPluginHostError(c, err)
		return
	}
	InvalidatePluginModelsCache(view.Kind)
	recordAdminAudit(c, "plugin.install_store", view.ID, fmt.Sprintf("kind=%s version=%s", view.Kind, view.Version))
	RespSuccess(c, view)
}

func testExternalPluginAccount(c *gin.Context, st *store.Store, acc *store.Account) {
	kind := platform.NormalizeKind(acc.Platform)
	adapter := platform.GetAdapter(kind)
	if adapter == nil {
		RespError(c, http.StatusNotImplemented, fmt.Sprintf("plugin adapter for platform %q is not active", kind))
		return
	}
	if _, proxyErr := st.ResolveAccountProxyURL(acc, conf.GetApp().Proxy); proxyErr != nil {
		errMsg := proxyErr.Error()
		st.SetAccountError(acc.ID, errMsg)
		updated := st.GetAccount(acc.ID)
		recordAdminAudit(c, "account.test", acc.Name, fmt.Sprintf("platform=%s ok=false latency_ms=0 err=%s", kind, errMsg))
		RespSuccess(c, gin.H{
			"ok":         false,
			"refreshed":  false,
			"latency_ms": int64(0),
			"error":      errMsg,
			"account":    toAdminAccountView(updated),
		})
		return
	}
	creds := buildAccountCredentials(st, acc)
	start := time.Now()
	var probeOK bool
	var errMsg string

	if tester, ok := adapter.(platform.AccountTester); ok {
		res, err := tester.TestAccount(c.Request.Context(), creds)
		if err != nil {
			errMsg = err.Error()
		} else if !res.OK {
			errMsg = strings.TrimSpace(res.Error)
			if errMsg == "" {
				errMsg = "plugin account test returned unhealthy"
			}
		} else {
			probeOK = true
		}
	} else {
		models, err := adapter.Models(c.Request.Context(), creds)
		if err != nil {
			errMsg = err.Error()
		} else if len(models) == 0 {
			errMsg = "plugin returned empty model list"
		} else {
			probeOK = true
		}
	}

	latency := time.Since(start).Milliseconds()
	if probeOK {
		_, _ = st.ClearAccountError(acc.ID)
	} else {
		st.SetAccountError(acc.ID, errMsg)
	}
	updated := st.GetAccount(acc.ID)
	recordAdminAudit(c, "account.test", acc.Name, fmt.Sprintf("platform=%s ok=%v latency_ms=%d err=%s", kind, probeOK, latency, errMsg))
	RespSuccess(c, gin.H{
		"ok":         probeOK,
		"refreshed":  false,
		"latency_ms": latency,
		"error":      errMsg,
		"account":    toAdminAccountView(updated),
	})
}

func refreshExternalPluginAccount(c *gin.Context, st *store.Store, acc *store.Account) {
	kind := platform.NormalizeKind(acc.Platform)
	if desc, hasDesc := platform.GetDescriptor(kind); hasDesc && !desc.Capabilities.Refresh {
		RespError(c, http.StatusBadRequest, fmt.Sprintf("platform %q does not support token refresh", kind))
		return
	}
	adapter := platform.GetAdapter(kind)
	if adapter == nil {
		RespError(c, http.StatusNotImplemented, fmt.Sprintf("plugin adapter for platform %q is not active", kind))
		return
	}
	refresher, ok := adapter.(platform.AccountRefresher)
	if !ok {
		RespError(c, http.StatusBadRequest, fmt.Sprintf("platform %q does not support token refresh", kind))
		return
	}
	if _, proxyErr := st.ResolveAccountProxyURL(acc, conf.GetApp().Proxy); proxyErr != nil {
		RespError(c, http.StatusBadRequest, proxyErr.Error())
		return
	}
	res, err := refresher.RefreshAccount(c.Request.Context(), buildAccountCredentials(st, acc))
	if err != nil {
		RespError(c, http.StatusBadGateway, "plugin refresh failed: "+err.Error())
		return
	}
	var upd store.AccountUpdate
	if tok := strings.TrimSpace(res.AccessToken); tok != "" {
		upd.AccessToken = &tok
	}
	if rt := strings.TrimSpace(res.RefreshToken); rt != "" {
		upd.RefreshToken = &rt
	}
	if sess := strings.TrimSpace(res.SessionToken); sess != "" {
		upd.SessionToken = &sess
	}
	if res.ExpiresAt > 0 {
		exp := res.ExpiresAt
		upd.ExpiresAt = &exp
	}
	if len(res.Extra) > 0 {
		merged := make(map[string]string, len(acc.Extra)+len(res.Extra))
		for k, v := range acc.Extra {
			merged[k] = v
		}
		for k, v := range res.Extra {
			if strings.TrimSpace(v) != "" {
				merged[k] = v
			}
		}
		upd.Extra = merged
	}
	active := store.StatusActive
	upd.Status = &active
	updated, uerr := st.UpdateAccount(acc.ID, upd)
	if uerr != nil {
		RespStoreError(c, uerr)
		return
	}
	InvalidatePluginModelsCache(updated.Platform)
	recordAdminAudit(c, "account.refresh", acc.Name, fmt.Sprintf("platform=%s expires_at=%d", kind, updated.ExpiresAt))
	RespSuccess(c, toAdminAccountView(updated))
}
