package api_handler

import (
	"errors"
	"net/http"
	"phytomni-server/common"
	"phytomni-server/common/i18n"
	rxLog "phytomni-server/log"
	"phytomni-server/service/api_service"
	"phytomni-server/utils/errs"
	"strconv"

	"github.com/gin-gonic/gin"
)

func (ph *Handler) UnlockUser(ctx *gin.Context) {
	operatorName, exists := ctx.Get("username")
	if !exists {
		ctx.JSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "message": i18n.T(ctx, "common.not_logged_in")})
		return
	}

	// RESTful: target user id from path param /users/:id/unlock
	userIdStr := ctx.Param("id")
	if userIdStr == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "message": i18n.T(ctx, "permission.user_id_required")})
		return
	}
	userId, err := strconv.Atoi(userIdStr)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "message": i18n.T(ctx, "permission.user_id_invalid")})
		return
	}

	err = ph.service.UnlockUser(ctx, operatorName.(string), userId)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"code": http.StatusInternalServerError, "message": i18n.TMaybe(ctx, err.Error())})
		return
	}

	ctx.JSON(errs.SucResp("unlocked successfully"))
}

func (ph *Handler) PermissionUserTool(ctx *gin.Context) {
	name, _ := ctx.Get("username")

	resolution, err := ph.service.ResolveAgentPermissions(ctx, name.(string))
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"code": http.StatusInternalServerError, "message": i18n.T(ctx, "permission.tool_list_failed"), "token": ""})
		return
	}

	LoginRes := &common.LoginResponse{
		ToolList:       append([]string(nil), resolution.AllowedTools...),
		PermissionList: append([]string(nil), resolution.PermissionKeys...),
		Permission:     resolution.Role,
		ExpertEnabled:  ph.service.ExpertModeEnabled(),
	}
	if LoginRes.ToolList == nil {
		LoginRes.ToolList = []string{}
	}
	if LoginRes.PermissionList == nil {
		LoginRes.PermissionList = []string{}
	}

	ctx.JSON(errs.SucResp(LoginRes))
}

func (ph *Handler) PermissionUserList(ctx *gin.Context) {
	name, _ := ctx.Get("username")

	current, _ := strconv.Atoi(ctx.Query("current"))
	size, _ := strconv.Atoi(ctx.Query("size"))

	permission, code := ph.service.GetUpdateUserRegisterPermission(ctx, name.(string))
	if !permission {
		ctx.JSON(200, gin.H{"code": 403, "message": i18n.T(ctx, "permission.no_admin"), "token": ""})
		return
	}

	userList, total, totalPages, err := ph.service.GetUserList(ctx, current, size, code)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"code": http.StatusInternalServerError, "message": i18n.T(ctx, "permission.user_list_failed"), "token": ""})
		return
	}

	response := &common.UserListResponse{
		Total:      total,
		TotalPages: totalPages,
		UserList:   userList,
	}

	ctx.JSON(errs.SucResp(response))
}

func writeUserUpdateError(ctx *gin.Context, err error) {
	status, key := http.StatusInternalServerError, "permission.update_failed"
	switch {
	case errors.Is(err, api_service.ErrUserUpdateForbidden):
		status, key = http.StatusForbidden, "permission.update_forbidden"
	case errors.Is(err, api_service.ErrUserUpdateTargetNotFound):
		status, key = http.StatusNotFound, "permission.update_target_not_found"
	default:
		rxLog.Sugar().Errorw("user update failed", "err", err)
	}
	ctx.JSON(status, gin.H{"code": status, "message": i18n.T(ctx, key)})
}

func (ph *Handler) ModifyPermission(ctx *gin.Context) {
	name := ctx.GetString("username")
	userId, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "message": i18n.T(ctx, "permission.user_id_invalid")})
		return
	}
	// Both writes must be authorized before parsing the form.
	if err := ph.service.AuthorizeUserUpdate(ctx, name, userId); err != nil {
		writeUserUpdateError(ctx, err)
		return
	}

	code := ctx.PostForm("code")
	password := ctx.PostForm("password")
	var chatLimit *int
	if raw, present := ctx.GetPostForm("chat_limit"); code == "guest" && present {
		// users.chat_limit is a signed MySQL INT. An omitted limit is not zero.
		limit, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || limit < 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "message": i18n.T(ctx, "user_admin.chat_limit_invalid")})
			return
		}
		value := int(limit)
		chatLimit = &value
	}

	// A non-empty password means the admin is resetting this user's password.
	if password != "" {
		if len(password) < 8 || len(password) > 16 {
			ctx.JSON(http.StatusConflict, gin.H{"code": http.StatusConflict, "message": i18n.T(ctx, "permission.password_format_invalid")})
			return
		}
		if updatePass := ph.service.UpdateUserPassWord(ctx, password, userId); !updatePass {
			ctx.JSON(http.StatusConflict, gin.H{"code": http.StatusConflict, "message": i18n.T(ctx, "permission.change_password_failed")})
			return
		}
		ctx.JSON(errs.SucResp(userId))
		return
	}

	uId, err := ph.service.ModifyPermission(ctx, name, userId, code,
		ctx.PostForm("phone"), ctx.PostForm("organization"), ctx.PostForm("position"), chatLimit)
	if err != nil {
		writeUserUpdateError(ctx, err)
		return
	}

	ctx.JSON(errs.SucResp(gin.H{
		"up_id": uId,
	}))
}
