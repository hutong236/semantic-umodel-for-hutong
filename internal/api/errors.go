package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// apiError 携带 HTTP 状态、稳定错误码与脱敏后的详情，按 03-api.md 的错误信封输出。
type apiError struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

func (e *apiError) Error() string { return e.Code + ": " + e.Message }

func apiErrf(status int, code, message string, details map[string]any) *apiError {
	return &apiError{Status: status, Code: code, Message: message, Details: details}
}

func loginRequired() *apiError {
	return apiErrf(http.StatusUnauthorized, "LOGIN_REQUIRED", "未登录或会话已过期", nil)
}
func forbidden() *apiError {
	return apiErrf(http.StatusForbidden, "FORBIDDEN", "当前角色无权执行该操作", nil)
}
func csrfInvalid() *apiError {
	return apiErrf(http.StatusForbidden, "CSRF_INVALID", "缺少或无效的 CSRF 令牌", nil)
}
func revisionRequired() *apiError {
	return apiErrf(http.StatusPreconditionRequired, "REVISION_REQUIRED", "缺少 If-Match 修订头", nil)
}
func revisionMismatch() *apiError {
	return apiErrf(http.StatusPreconditionFailed, "REVISION_MISMATCH", "修订号已变化，请重新读取后提交", nil)
}

func notFound(what string) *apiError {
	return apiErrf(http.StatusNotFound, "NOT_FOUND", what+"不存在", nil)
}

func invalidJSON(err error) *apiError {
	return apiErrf(http.StatusBadRequest, "INVALID_JSON", "请求体不是合法 JSON 或包含未知字段: "+err.Error(), nil)
}

func requiredField(field string) *apiError {
	return apiErrf(http.StatusUnprocessableEntity, "REQUIRED_FIELD", "缺少必填字段 "+field, map[string]any{"path": field})
}

func invalidScope(message string) *apiError {
	return apiErrf(http.StatusUnprocessableEntity, "INVALID_SCOPE", message, nil)
}

func conflict(code, message string) *apiError {
	return apiErrf(http.StatusConflict, code, message, nil)
}

// mapStorageError 把存储层/触发器错误映射为稳定 HTTP 错误。
func mapStorageError(err error) *apiError {
	switch {
	case errors.Is(err, storage.ErrRevisionConflict):
		return revisionMismatch()
	case errors.Is(err, storage.ErrNotFound):
		return notFound("资源")
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "job in progress"):
		return conflict("JOB_BUSY", "存在进行中的任务，目标切换被拒绝")
	case strings.Contains(msg, "inactive schedule"):
		return conflict("TARGET_INACTIVE", "非活动目标不能启用调度")
	case strings.Contains(msg, "immutable target identity"):
		return invalidScope("目标身份三元组与锁定状态不可修改")
	case strings.Contains(msg, "UNIQUE constraint failed: users.login"):
		return conflict("LOGIN_CONFLICT", "登录名已存在")
	case strings.Contains(msg, "UNIQUE constraint failed: targets.endpoint"):
		return conflict("TARGET_EXISTS", "相同 endpoint、workspace、environment 的目标已存在")
	}
	return nil
}

// writeError 输出错误信封；未知错误一律 500 INTERNAL，不泄漏内部细节。
func writeError(c *gin.Context, err error) {
	var e *apiError
	if !errors.As(err, &e) {
		e = apiErrf(http.StatusInternalServerError, "INTERNAL", "服务器内部错误", nil)
	}
	payload := gin.H{"code": e.Code, "message": e.Message, "request_id": requestID(c)}
	if e.Details != nil {
		payload["details"] = e.Details
	}
	c.AbortWithStatusJSON(e.Status, payload)
}
