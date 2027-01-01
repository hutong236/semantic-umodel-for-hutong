package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
)

func (rt *Router) handleListUsers(c *gin.Context) {
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	users, next, err := rt.deps.Store.ListUsers(c.Request.Context(), limit, c.Query("cursor"))
	if err != nil {
		writeError(c, err)
		return
	}
	items := make([]userDTO, 0, len(users))
	for _, u := range users {
		items = append(items, toUserDTO(u))
	}
	c.JSON(http.StatusOK, pageDTO{Items: items, NextCursor: next})
}

func (rt *Router) handleCreateUser(c *gin.Context) {
	var in UserCreateInput
	if !bindJSON(c, &in) {
		return
	}
	authCtx := authFrom(c)
	user, err := rt.svc.CreateUser(c.Request.Context(), authCtx.User, in)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toUserDTO(user))
}

func (rt *Router) handleUpdateUser(c *gin.Context) {
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var in UserEditInput
	if !bindJSON(c, &in) {
		return
	}
	if in.Role == nil && in.Enabled == nil && in.NewPassword == nil {
		writeError(c, invalidScope("至少提供 role、enabled 或 new_password 之一"))
		return
	}
	authCtx := authFrom(c)
	user, err := rt.svc.UpdateUser(c.Request.Context(), authCtx.User, c.Param("user_id"), expected, in)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, user.Version)
	c.JSON(http.StatusOK, toUserDTO(user))
}

func (rt *Router) handleListAudit(c *gin.Context) {
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	filter := audit.Filter{
		TargetID: c.Query("target_id"),
		Action:   c.Query("action"),
		ActorID:  c.Query("actor_id"),
		Limit:    limit,
		Cursor:   c.Query("cursor"),
	}
	if raw := c.Query("from"); raw != "" {
		from, err := parseTimeParam(raw)
		if err != nil {
			writeError(c, invalidScope("from 必须是 RFC 3339 时间"))
			return
		}
		filter.From = &from
	}
	if raw := c.Query("to"); raw != "" {
		to, err := parseTimeParam(raw)
		if err != nil {
			writeError(c, invalidScope("to 必须是 RFC 3339 时间"))
			return
		}
		filter.To = &to
	}
	items, next, err := rt.deps.Audit.Query(c.Request.Context(), filter)
	if err != nil {
		writeError(c, err)
		return
	}
	dtos := make([]auditDTO, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, toAuditDTO(item))
	}
	c.JSON(http.StatusOK, pageDTO{Items: dtos, NextCursor: next})
}

func parseTimeParam(raw string) (int64, error) {
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return 0, err
	}
	return at.Unix(), nil
}
