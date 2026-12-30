package service

import (
	"chat2api/app/common"
	"chat2api/app/middleware"
	"chat2api/app/store"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// sub2api 标准响应信封：{code, message, data}

func RespSuccess(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    data,
	})
}

func RespCreated(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, gin.H{
		"code":    0,
		"message": "success",
		"data":    data,
	})
}

func RespPaginated[T any](c *gin.Context, res store.PageResult[T]) {
	RespSuccess(c, res)
}

func RespError(c *gin.Context, status int, msg string) {
	if c != nil && c.GetBool(common.BodyTooLargeContextKey) && status == http.StatusBadRequest {
		status = http.StatusRequestEntityTooLarge
		msg = "request body too large"
	}
	c.AbortWithStatusJSON(status, gin.H{
		"code":    status,
		"message": msg,
	})
}

func RespStoreError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		RespError(c, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrConflict):
		RespError(c, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrInvalidInput):
		RespError(c, http.StatusBadRequest, err.Error())
	default:
		RespError(c, http.StatusInternalServerError, err.Error())
	}
}

func requireStore(c *gin.Context) *store.Store {
	st := store.Get()
	if st == nil {
		RespError(c, http.StatusServiceUnavailable, "management store is unavailable")
		return nil
	}
	return st
}

func parsePathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id <= 0 {
		RespError(c, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

func parsePageParams(c *gin.Context) store.PageParams {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	groupID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("group_id")), 10, 64)
	userID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("user_id")), 10, 64)
	return store.PageParams{
		Page:      page,
		PageSize:  pageSize,
		Search:    strings.TrimSpace(c.Query("search")),
		Status:    strings.TrimSpace(c.Query("status")),
		Role:      strings.TrimSpace(c.Query("role")),
		Platform:  strings.TrimSpace(c.Query("platform")),
		Type:      strings.TrimSpace(c.Query("type")),
		SortBy:    strings.TrimSpace(c.Query("sort_by")),
		SortOrder: strings.TrimSpace(c.Query("sort_order")),
		GroupID:   groupID,
		UserID:    userID,
	}
}

func recordAdminAudit(c *gin.Context, action, target, detail string) {
	st := store.Get()
	if st == nil {
		return
	}
	c.Set("audit_manual", true)
	actor := "admin"
	if u := middleware.StoreUserFromContext(c); u != nil {
		actor = u.Email
	}
	st.AppendAudit(actor, action, target, detail)
}
