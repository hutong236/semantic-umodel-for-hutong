package api

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
)

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

func jsonNewDecoder(r io.Reader) *json.Decoder {
	return json.NewDecoder(r)
}

// loginInput 对齐 Login schema。
type loginInput struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

func (rt *Router) handleLogin(c *gin.Context) {
	var in loginInput
	if !bindJSON(c, &in) {
		return
	}
	ip := c.ClientIP()
	result, err := rt.deps.Sessions.Login(c.Request.Context(), in.Login, in.Password, rt.now(), ip)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrRateLimited):
			var retry *auth.RateLimitError
			_ = errors.As(err, &retry)
			details := map[string]any{}
			if retry != nil {
				// 下限取 1：不足 1 秒的等待窗口也给出非零建议值，客户端不会把 0 当作「未限速」。
				details["retry_after_seconds"] = max(1, int(retry.RetryAfter.Seconds()))
			}
			_ = rt.deps.Audit.Record(c.Request.Context(), audit.Entry{
				RequestID: requestID(c),
				Action:    audit.ActionLoginRateLimited,
				Resource:  "/api/v1/session",
				Outcome:   audit.OutcomeDenied,
				Detail:    map[string]any{"source": "ip-limited"},
			})
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code": "RATE_LIMITED", "message": "登录尝试过于频繁，请稍后重试",
				"request_id": requestID(c), "details": details,
			})
		case errors.Is(err, auth.ErrInvalidCredentials):
			// 审计不含口令；未知账号只记录登录名。
			_ = rt.deps.Audit.Record(c.Request.Context(), audit.Entry{
				RequestID: requestID(c),
				Action:    audit.ActionSessionLogin,
				Resource:  "/api/v1/session",
				Outcome:   audit.OutcomeFailure,
				Detail:    map[string]any{"login": in.Login},
			})
			writeError(c, apiErrf(http.StatusUnauthorized, "INVALID_CREDENTIALS", "登录名或口令不正确", nil))
		default:
			writeError(c, err)
		}
		return
	}
	_ = rt.deps.Audit.Record(c.Request.Context(), audit.Entry{
		ActorID:   result.User.ID,
		RequestID: requestID(c),
		Action:    audit.ActionSessionLogin,
		Resource:  "/api/v1/session",
		Outcome:   audit.OutcomeSuccess,
	})
	active := rt.activeTargetID(c)
	// 显式写 Set-Cookie 以表达 SameSite=Lax；HttpOnly、Secure、Path=/ 见 03-api.md 第 1 节。
	c.Writer.Header().Add("Set-Cookie",
		SessionCookie+"="+result.Token+"; Path=/; Max-Age="+strconv.Itoa(int(auth.SessionTTL.Seconds()))+
			"; HttpOnly; Secure; SameSite=Lax")
	c.JSON(http.StatusOK, sessionDTO{
		User:           toUserDTO(result.User),
		ExpiresAt:      result.ExpiresAt,
		CSRFToken:      result.CSRFToken,
		ActiveTargetID: active,
	})
}

func (rt *Router) activeTargetID(c *gin.Context) string {
	target, err := rt.deps.Store.ActiveTarget(c.Request.Context())
	if err != nil {
		return ""
	}
	return target.ID
}

func (rt *Router) handleGetSession(c *gin.Context) {
	authCtx := authFrom(c)
	c.JSON(http.StatusOK, sessionDTO{
		User:           toUserDTO(authCtx.User),
		ExpiresAt:      authCtx.ExpiresAt,
		CSRFToken:      rt.deps.Sessions.CSRFToken(authCtx.Token),
		ActiveTargetID: rt.activeTargetID(c),
	})
}

func (rt *Router) handleLogout(c *gin.Context) {
	authCtx := authFrom(c)
	if err := rt.deps.Sessions.Logout(c.Request.Context(), authCtx.Token); err != nil {
		writeError(c, err)
		return
	}
	_ = rt.deps.Audit.Record(c.Request.Context(), audit.Entry{
		ActorID: authCtx.User.ID, RequestID: requestID(c),
		Action: audit.ActionSessionLogout, Resource: "/api/v1/session", Outcome: audit.OutcomeSuccess,
	})
	c.Writer.Header().Add("Set-Cookie", SessionCookie+"=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax")
	c.Status(http.StatusNoContent)
}

// passwordChangeInput 对齐 PasswordChange schema。
type passwordChangeInput struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (rt *Router) handleChangePassword(c *gin.Context) {
	var in passwordChangeInput
	if !bindJSON(c, &in) {
		return
	}
	if in.NewPassword == "" {
		writeError(c, requiredField("new_password"))
		return
	}
	authCtx := authFrom(c)
	if _, err := rt.deps.Sessions.ChangePassword(c.Request.Context(), authCtx.User.ID,
		in.CurrentPassword, in.NewPassword, rt.now()); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeError(c, apiErrf(http.StatusUnauthorized, "INVALID_CREDENTIALS", "当前口令不正确", nil))
			return
		}
		writeError(c, err)
		return
	}
	_ = rt.deps.Audit.Record(c.Request.Context(), audit.Entry{
		ActorID: authCtx.User.ID, RequestID: requestID(c),
		Action: audit.ActionPasswordChange, Resource: "/api/v1/me/password", Outcome: audit.OutcomeSuccess,
	})
	c.Status(http.StatusNoContent)
}
