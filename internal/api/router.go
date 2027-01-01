package api

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/auth"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/jobs"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/secret"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// SessionCookie 是会话 Cookie 名与属性（03-api.md 第 1 节）。
const SessionCookie = "umodel_session"

const csrfHeader = "X-CSRF-Token"

// Dependencies 是路由需要的全部依赖；由 internal/app 装配注入。
type Dependencies struct {
	Store    *storage.Store
	Secret   *secret.Manager
	Sessions *auth.Sessions
	Limiter  *auth.Limiter
	Audit    *audit.Recorder
	Logger   *slog.Logger
	Runner   *jobs.Runner
	// TrustedProxies 是可信代理网段（SYNC_TRUSTED_PROXIES）；nil 表示不信任任何代理。
	TrustedProxies []string
	Now            func() time.Time
}

// Router 是 M1 的 HTTP 适配层。
type Router struct {
	deps Dependencies
	svc  *Service
}

// NewRouter 组装 Gin 路由；全部业务路由前缀 /api/v1，健康探针由装配层持有。
func NewRouter(deps Dependencies) http.Handler {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	gin.SetMode(gin.ReleaseMode)
	rt := &Router{deps: deps, svc: newService(deps.Store, deps.Secret, deps.Sessions, deps.Audit, deps.Now)}
	r := gin.New()
	// 不信任任何代理（gin 默认信任所有代理且 ForwardedByClientIP=true）：
	// ClientIP 退回 TCP 对端地址，X-Forwarded-For 不再影响登录限速等按来源 IP
	// 的判定，攻击者轮换 XFF 无法绕过 (账号,IP) 计数。反向代理部署下 IP 维度
	// 退化为代理地址，仍优于攻击者可控；M2 经 SYNC_TRUSTED_PROXIES 注入可信
	// 网段后再放开（空列表维持默认）。
	if err := r.SetTrustedProxies(deps.TrustedProxies); err != nil {
		// 入口已按 CIDR 校验过；到这里仍失败说明配置在传递中被篡改，
		// 回退到“不信任任何代理”并记录，而不是以非法状态提供服务。
		deps.Logger.Error("可信代理网段非法，回退为不信任任何代理", "err", err)
		_ = r.SetTrustedProxies(nil)
	}
	r.Use(gin.CustomRecovery(func(c *gin.Context, err any) {
		writeError(c, apiErrf(http.StatusInternalServerError, "INTERNAL", "服务器内部错误", nil))
	}))
	r.Use(requestIDMiddleware())
	r.Use(accessLog(deps.Logger))
	// 未知路径统一输出错误信封（gin 默认输出纯文本 404）。HandleMethodNotAllowed
	// 保持默认关闭，方法不匹配同样落入 NoRoute 返回 404 NOT_FOUND；NoMethod
	// 处理器兜底，未来若开启方法级判定仍输出结构化信封。
	notFoundEnvelope := func(c *gin.Context) {
		writeError(c, apiErrf(http.StatusNotFound, "NOT_FOUND", "请求的资源不存在", nil))
	}
	r.NoRoute(notFoundEnvelope)
	r.NoMethod(notFoundEnvelope)

	v1 := r.Group("/api/v1")
	// 登录不校验会话。
	v1.POST("/session", rt.handleLogin)

	v1.Use(rt.requireSession())
	// 除登录外所有变更需 CSRF。
	v1.Use(rt.requireCSRF())

	v1.GET("/session", rt.handleGetSession)
	v1.DELETE("/session", rt.handleLogout)
	v1.POST("/me/password", rt.handleChangePassword)

	v1.GET("/targets", rt.handleListTargets)
	v1.GET("/targets/:target_id", rt.handleGetTarget)
	v1.GET("/targets/:target_id/settings", rt.handleGetSettings)
	v1.GET("/targets/:target_id/schedule", rt.handleGetSchedule)
	v1.GET("/targets/:target_id/credentials/:owner", rt.handleGetCredential)

	// M2：模型与运行历史（全员读）。
	v1.GET("/targets/:target_id/model", rt.handleGetModel)
	v1.GET("/targets/:target_id/model/check", rt.handleModelCheck)
	v1.GET("/targets/:target_id/runs", rt.handleListRuns)
	v1.GET("/targets/:target_id/runs/:run_id", rt.handleGetRun)
	v1.GET("/targets/:target_id/runs/:run_id/steps", rt.handleListSteps)
	v1.GET("/targets/:target_id/runs/:run_id/batches", rt.handleListBatches)
	v1.GET("/targets/:target_id/runs/:run_id/issues", rt.handleListIssues)
	v1.GET("/targets/:target_id/runs/:run_id/results", rt.handleResults)
	v1.GET("/targets/:target_id/runs/:run_id/diff", rt.handleDiff)
	v1.GET("/targets/:target_id/runs/:run_id/lineage", rt.handleLineage)
	v1.GET("/targets/:target_id/runs/:run_id/neighbors", rt.handleNeighbors)

	// M2：来源读取（全员读；连接参数不含秘密）。
	v1.GET("/targets/:target_id/sources/:source/connection", rt.handleGetConnection)
	v1.GET("/targets/:target_id/sources/:source/snapshot", rt.handleGetSnapshot)
	v1.GET("/targets/:target_id/sources/:source/snapshots/:snapshot_id/records", rt.handleListRecords)
	v1.GET("/targets/:target_id/sources/:source/selection", rt.handleGetSelection)
	v1.GET("/targets/:target_id/sources/:source/mapping", rt.handleGetMapping)

	// 设计者及以上：整理与试算。
	editor := v1.Group("")
	editor.Use(rt.requireRole("admin", "designer"))
	{
		editor.PUT("/targets/:target_id/sources/:source/selection", rt.handlePutSelection)
		editor.PUT("/targets/:target_id/sources/:source/mapping", rt.handlePutMapping)
		editor.POST("/targets/:target_id/sources/:source/preview", rt.handlePreview)
		editor.POST("/targets/:target_id/trials", rt.handleCreateTrial)
	}

	// 运维及以上：采集与写入。
	operator := v1.Group("")
	operator.Use(rt.requireRole("admin", "operator"))
	{
		operator.POST("/targets/:target_id/sources/:source/collections", rt.handleCollect)
		operator.POST("/targets/:target_id/sync-runs", rt.handleCreateSync)
	}

	admin := v1.Group("")
	admin.Use(rt.requireAdmin())
	{
		admin.GET("/users", rt.handleListUsers)
		admin.POST("/users", rt.handleCreateUser)
		admin.PATCH("/users/:user_id", rt.handleUpdateUser)
		admin.GET("/audit", rt.handleListAudit)
		admin.POST("/targets", rt.handleCreateTarget)
		admin.POST("/targets/:target_id/activate", rt.handleActivateTarget)
		admin.PUT("/targets/:target_id/settings", rt.handlePutSettings)
		admin.PUT("/targets/:target_id/schedule", rt.handlePutSchedule)
		admin.PUT("/targets/:target_id/credentials/:owner", rt.handlePutCredential)
		admin.DELETE("/targets/:target_id/credentials/:owner", rt.handleDeleteCredential)
		admin.PUT("/targets/:target_id/sources/:source/connection", rt.handlePutConnection)
		admin.POST("/targets/:target_id/sources/:source/test", rt.handleTestConnection)
	}
	return r
}

func requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := domain.NewID()
		c.Set("request_id", id)
		c.Header("X-Request-Id", id)
		c.Next()
	}
}

func requestID(c *gin.Context) string {
	if v, ok := c.Get("request_id"); ok {
		if id, ok := v.(string); ok {
			return id
		}
	}
	return ""
}

// accessLog 按 07-observability 的约定输出结构化访问日志：method、path、status、
// duration、request_id；任务型请求在处理器设置 run_id 后一并记录（M2a 由同步执行的
// 任务处理器驱动）。
func accessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		attrs := []any{
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"duration", time.Since(start).String(),
			"request_id", requestID(c),
		}
		if runID, ok := c.Get("run_id"); ok {
			attrs = append(attrs, "run_id", runID)
		}
		logger.Info("request", attrs...)
	}
}

func (rt *Router) now() time.Time { return rt.deps.Now() }

func (rt *Router) requireSession() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(SessionCookie)
		if err != nil || token == "" {
			writeError(c, loginRequired())
			return
		}
		authCtx, err := rt.deps.Sessions.Authenticate(c.Request.Context(), token, rt.now())
		if err != nil {
			writeError(c, loginRequired())
			return
		}
		c.Set("auth", authCtx)
		c.Next()
	}
}

// requireCSRF 校验 X-CSRF-Token：SHA-256 摘要与会话行中的摘要恒定时间比较。
func (rt *Router) requireCSRF() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		header := c.GetHeader(csrfHeader)
		if header == "" {
			writeError(c, csrfInvalid())
			return
		}
		authCtx := authFrom(c)
		sum := sha256Hex(header)
		if subtle.ConstantTimeCompare([]byte(sum), []byte(authCtx.CSRFHash)) != 1 {
			writeError(c, csrfInvalid())
			return
		}
		c.Next()
	}
}

func (rt *Router) requireAdmin() gin.HandlerFunc {
	return rt.requireRole("admin")
}

// requireRole 校验角色矩阵；越权请求写审计（actor、request_id、资源、denied）。
func (rt *Router) requireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := authFrom(c)
		for _, role := range roles {
			if authCtx.User.Role == role {
				c.Next()
				return
			}
		}
		writeError(c, forbidden())
		_ = rt.deps.Audit.Record(c.Request.Context(), audit.Entry{
			TargetID:  c.Param("target_id"),
			ActorID:   authCtx.User.ID,
			RequestID: requestID(c),
			Action:    audit.ActionForbidden,
			Resource:  c.Request.URL.Path,
			Outcome:   audit.OutcomeDenied,
			Detail:    map[string]any{"role": authCtx.User.Role, "method": c.Request.Method},
		})
	}
}

func authFrom(c *gin.Context) *auth.AuthContext {
	if v, ok := c.Get("auth"); ok {
		if ctx, ok := v.(*auth.AuthContext); ok {
			return ctx
		}
	}
	return &auth.AuthContext{}
}

func sha256Hex(s string) string {
	// 与 auth.hashToken 相同摘要算法；此处独立实现避免导出内部符号。
	sum := sha256Sum([]byte(s))
	return hex.EncodeToString(sum)
}

// bindJSON 严格解析请求体：未知字段返回 400（OpenAPI additionalProperties: false）。
func bindJSON(c *gin.Context, dst any) bool {
	dec := jsonNewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(c, invalidJSON(err))
		return false
	}
	return true
}

// parseLimit 解析 limit（默认 50，最大 100）。
func parseLimit(c *gin.Context) (int, error) {
	raw := c.Query("limit")
	if raw == "" {
		return 50, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 100 {
		return 0, invalidScope("limit 必须介于 1 与 100 之间")
	}
	return limit, nil
}

// parseIfMatch 解析双引号修订号；缺失 428，格式非法 400。
func parseIfMatch(c *gin.Context) (int, error) {
	raw := c.GetHeader("If-Match")
	if raw == "" {
		return 0, revisionRequired()
	}
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, `"`)
	trimmed = strings.TrimSuffix(trimmed, `"`)
	revision, err := strconv.Atoi(trimmed)
	if err != nil || revision < 1 {
		return 0, invalidScope("If-Match 必须是带双引号的修订号，如 \"12\"")
	}
	return revision, nil
}

func setETag(c *gin.Context, revision int) {
	c.Header("ETag", "\""+strconv.Itoa(revision)+"\"")
}

func (rt *Router) auditFailure(c *gin.Context, action string, err error) {
	authCtx := authFrom(c)
	ctx := context.Background()
	_ = rt.deps.Audit.Record(ctx, audit.Entry{
		TargetID:  c.Param("target_id"),
		ActorID:   authCtx.User.ID,
		RequestID: requestID(c),
		Action:    action,
		Resource:  c.Request.URL.Path,
		Outcome:   audit.OutcomeFailure,
		Detail:    map[string]any{"error_code": errorCode(err)},
	})
}

func errorCode(err error) string {
	var e *apiError
	if errors.As(err, &e) {
		return e.Code
	}
	return "INTERNAL"
}
