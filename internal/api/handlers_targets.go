package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

func (rt *Router) handleListTargets(c *gin.Context) {
	limit, err := parseLimit(c)
	if err != nil {
		writeError(c, err)
		return
	}
	targets, next, err := rt.deps.Store.ListTargets(c.Request.Context(), limit, c.Query("cursor"))
	if err != nil {
		writeError(c, err)
		return
	}
	items := make([]targetDTO, 0, len(targets))
	for _, t := range targets {
		items = append(items, toTargetDTO(t))
	}
	c.JSON(http.StatusOK, pageDTO{Items: items, NextCursor: next})
}

func (rt *Router) handleGetTarget(c *gin.Context) {
	target, err := rt.deps.Store.TargetByID(c.Request.Context(), c.Param("target_id"))
	if err != nil {
		writeError(c, mapLookup(err, "目标"))
		return
	}
	setETag(c, target.Revision)
	c.JSON(http.StatusOK, toTargetDTO(target))
}

func (rt *Router) handleCreateTarget(c *gin.Context) {
	var in TargetCreateInput
	if !bindJSON(c, &in) {
		return
	}
	authCtx := authFrom(c)
	target, err := rt.svc.CreateTarget(c.Request.Context(), authCtx.User, in)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, target.Revision)
	c.JSON(http.StatusCreated, toTargetDTO(target))
}

func (rt *Router) handleActivateTarget(c *gin.Context) {
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var in ActivateTargetInput
	if !bindJSON(c, &in) {
		return
	}
	if in.ConfirmWorkspace == "" {
		writeError(c, requiredField("confirm_workspace"))
		return
	}
	authCtx := authFrom(c)
	target, err := rt.svc.ActivateTarget(c.Request.Context(), authCtx.User, c.Param("target_id"), in.ConfirmWorkspace, expected)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, target.Revision)
	c.JSON(http.StatusOK, toTargetDTO(target))
}

func (rt *Router) loadTarget(c *gin.Context) (storage.Target, bool) {
	target, err := rt.deps.Store.TargetByID(c.Request.Context(), c.Param("target_id"))
	if err != nil {
		writeError(c, mapLookup(err, "目标"))
		return storage.Target{}, false
	}
	return target, true
}

func (rt *Router) handleGetSettings(c *gin.Context) {
	target, ok := rt.loadTarget(c)
	if !ok {
		return
	}
	body, _, err := rt.deps.Store.LatestConfig(c.Request.Context(), target.ID, "settings", "", "", target.Revision)
	if err != nil {
		writeError(c, mapLookup(err, "settings 配置"))
		return
	}
	var dto settingsDTO
	if err := json.Unmarshal(body, &dto); err != nil {
		writeError(c, apiErrf(http.StatusInternalServerError, "INTERNAL", "settings 配置损坏", nil))
		return
	}
	setETag(c, target.Revision)
	c.JSON(http.StatusOK, dto)
}

func (rt *Router) handlePutSettings(c *gin.Context) {
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var in settingsDTO
	if !bindJSON(c, &in) {
		return
	}
	authCtx := authFrom(c)
	revision, err := rt.svc.SaveSettings(c.Request.Context(), authCtx.User, c.Param("target_id"), expected, in)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

func (rt *Router) handleGetSchedule(c *gin.Context) {
	target, ok := rt.loadTarget(c)
	if !ok {
		return
	}
	body, _, err := rt.deps.Store.LatestConfig(c.Request.Context(), target.ID, "schedule", "", "", target.Revision)
	if err != nil {
		writeError(c, mapLookup(err, "schedule 配置"))
		return
	}
	var dto scheduleDTO
	if err := json.Unmarshal(body, &dto); err != nil {
		writeError(c, apiErrf(http.StatusInternalServerError, "INTERNAL", "schedule 配置损坏", nil))
		return
	}
	setETag(c, target.Revision)
	c.JSON(http.StatusOK, dto)
}

func (rt *Router) handlePutSchedule(c *gin.Context) {
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var in scheduleDTO
	if !bindJSON(c, &in) {
		return
	}
	authCtx := authFrom(c)
	revision, err := rt.svc.SaveSchedule(c.Request.Context(), authCtx.User, c.Param("target_id"), expected, in)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

// credentialStatusGET 全角色可用，只返回 configured 与 version。
func (rt *Router) handleGetCredential(c *gin.Context) {
	target, ok := rt.loadTarget(c)
	if !ok {
		return
	}
	credential, err := rt.deps.Store.Credential(c.Request.Context(), target.ID, c.Param("owner"))
	if errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusOK, credentialStatusDTO{Configured: false})
		return
	}
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, credentialStatusDTO{Configured: true, Version: credential.Version})
}

func (rt *Router) handlePutCredential(c *gin.Context) {
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var in SecretInput
	if !bindJSON(c, &in) {
		return
	}
	authCtx := authFrom(c)
	revision, err := rt.svc.SaveCredential(c.Request.Context(), authCtx.User,
		c.Param("target_id"), c.Param("owner"), expected, in)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

func (rt *Router) handleDeleteCredential(c *gin.Context) {
	expected, err := parseIfMatch(c)
	if err != nil {
		writeError(c, err)
		return
	}
	authCtx := authFrom(c)
	revision, err := rt.svc.DeleteCredential(c.Request.Context(), authCtx.User,
		c.Param("target_id"), c.Param("owner"), expected)
	if err != nil {
		writeError(c, err)
		return
	}
	setETag(c, revision)
	c.JSON(http.StatusOK, revisionDTO{Revision: revision})
}

// mapLookup 统一 ErrNotFound → 404，其余错误先过触发器/冲突映射。
func mapLookup(err error, what string) error {
	if errors.Is(err, storage.ErrNotFound) {
		return notFound(what)
	}
	if mapped := mapStorageError(err); mapped != nil {
		return mapped
	}
	return err
}
