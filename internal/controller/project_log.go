package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/model"
)

func projectLogAccess(c *gin.Context) (model.ProjectLogAccess, bool) {
	pc, ok := legacyProjectContext(c, "")
	if !ok {
		return model.ProjectLogAccess{}, false
	}
	access, err := model.NewProjectLogAccess(pc.Project, pc.Member)
	if err != nil {
		projectFailure(c, err)
		return access, false
	}
	if err := access.Narrow(c.Request.Context(), c.Query("user_id"), c.Query("token_id")); err != nil {
		projectFailure(c, err)
		return access, false
	}
	return access, true
}
func projectLogFilter(c *gin.Context) model.ProjectLogFilter {
	kind := logKind(c)
	start, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	return model.ProjectLogFilter{
		Type:          kind,
		Start:         start,
		End:           end,
		Model:         c.Query("model_name"),
		Client:        c.Query("client"),
		TokenName:     c.Query("token_name"),
		Group:         c.Query("group"),
		Reason:        c.Query("reason"),
		Rejected:      c.Query("result") == "rejected",
		Keyword:       c.Query("keyword"),
		EffortClamped: c.Query("effort_clamped") == "true",
		RequestOnly:   kind == model.LogTypeUnknown && c.Query("include_legacy") != "true",
	}
}
