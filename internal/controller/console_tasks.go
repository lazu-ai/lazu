package controller

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

// consoleTaskPromptMax bounds the prompt a row carries. The console copies
// the whole prompt, so the bound is well above what a model accepts.
const consoleTaskPromptMax = 20000

// consoleTaskReferenceMax is how many reference thumbnails a row carries.
const consoleTaskReferenceMax = 9

// consoleTaskPrincipal scopes the Tasks view the way the usage log is scoped:
// a member sees their own jobs, a manager everyone's, and the log's member
// filter narrows a manager to one person.
func consoleTaskPrincipal(access model.ProjectLogAccess) model.ProjectPrincipal {
	principal := model.ProjectPrincipal{
		ProjectID:      access.Project.ID,
		PayerUserID:    access.Project.OwnerUserID,
		ActorUserID:    access.Viewer.UserID,
		ConsoleReadAll: access.Viewer.IsManager() && access.ActorID == nil,
	}
	if access.ActorID != nil {
		principal.ActorUserID = *access.ActorID
	}
	return principal
}

func consoleTaskFilter(c *gin.Context, access model.ProjectLogAccess) model.MediaJobConsoleFilter {
	filter := model.MediaJobConsoleFilter{
		Status:    strings.TrimSpace(c.Query("status")),
		Kind:      c.Query("kind"),
		ModelName: c.Query("model_name"),
		TokenID:   access.TokenID,
		Query:     c.Query("q"),
	}
	filter.Start, _ = strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	filter.End, _ = strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	return filter
}

// GetUserTasks lists the project's media jobs for the console's Tasks view,
// with the summary strip for the same range.
func GetUserTasks(c *gin.Context) {
	access, ok := projectLogAccess(c)
	if !ok {
		return
	}
	principal := consoleTaskPrincipal(access)
	filter := consoleTaskFilter(c, access)
	page := common.GetPageQuery(c)
	rows, total, err := model.ListMediaJobsForConsole(principal, filter, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		logFailure(c, err)
		return
	}
	now := time.Now()
	summary, err := model.SummarizeMediaJobsForConsole(principal, filter, now)
	if err != nil {
		logFailure(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"items":     consoleTaskViews(c.Request.Context(), rows, now),
		"total":     total,
		"page":      page.GetPage(),
		"page_size": page.GetPageSize(),
		"summary":   summary,
	})
}

// GetAllTasks is the platform-wide Tasks view for administrators: every
// account's jobs, with who made each, filterable by user_id.
func GetAllTasks(c *gin.Context) {
	filter := model.MediaJobConsoleFilter{
		Status:      strings.TrimSpace(c.Query("status")),
		Kind:        c.Query("kind"),
		ModelName:   c.Query("model_name"),
		Query:       c.Query("q"),
		AllAccounts: true,
	}
	filter.Start, _ = strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	filter.End, _ = strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	filter.UserID, _ = strconv.Atoi(c.Query("user_id"))
	everyone := model.ProjectPrincipal{}
	page := common.GetPageQuery(c)
	rows, total, err := model.ListMediaJobsForConsole(everyone, filter, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		logFailure(c, err)
		return
	}
	now := time.Now()
	summary, err := model.SummarizeMediaJobsForConsole(everyone, filter, now)
	if err != nil {
		logFailure(c, err)
		return
	}
	items := consoleTaskViews(c.Request.Context(), rows, now)
	userIDs := make([]int, 0, len(rows))
	for _, row := range rows {
		userIDs = append(userIDs, row.ActorID())
	}
	names, _ := model.UserNamesByID(userIDs)
	for i, row := range rows {
		items[i].UserID = row.ActorID()
		items[i].Username = names[row.ActorID()]
	}
	common.ApiSuccess(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page.GetPage(),
		"page_size": page.GetPageSize(),
		"summary":   summary,
	})
}

func consoleTaskViews(ctx context.Context, jobs []model.MediaJob, now time.Time) []dto.ConsoleTaskObject {
	views, stored := mediaJobViews(ctx, jobs, false, now)
	tokenIDs := make([]int, 0, len(jobs))
	for _, job := range jobs {
		if job.TokenID != nil && *job.TokenID > 0 {
			tokenIDs = append(tokenIDs, *job.TokenID)
		}
	}
	names, _ := model.TokenNamesByID(tokenIDs)
	charges, err := model.MediaJobChargedAmounts(jobs)
	if err != nil {
		common.SysError("console tasks: read request charges: " + err.Error())
	}
	out := make([]dto.ConsoleTaskObject, len(jobs))
	for i, job := range jobs {
		fields := map[string]any{}
		_ = common.Unmarshal(job.RequestSnapshot, &fields)
		hold := int64(model.MediaJobHoldAmount(job))
		charge := int64(charges[i])
		task := dto.ConsoleTaskObject{
			MediaJobObject: views[i],
			Prompt:         consoleTaskPrompt(fields),
			Spec:           consoleTaskSpec(fields),
			ReferenceURLs:  consoleTaskReferenceURLs(fields),
			HoldMicrousd:   hold,
			ChargeMicrousd: charge,
		}
		switch job.Status {
		case model.MediaJobStatusFailed:
			task.RefundMicrousd = hold
		case model.MediaJobStatusSucceeded:
			if hold > charge {
				task.RefundMicrousd = hold - charge
			}
			task.FileExpired = job.ArtifactFileID != "" && !stored[i]
		}
		if job.TokenID != nil && *job.TokenID > 0 {
			task.TokenName = names[*job.TokenID]
			task.KeyDeleted = task.TokenName == ""
		}
		out[i] = task
	}
	return out
}

func consoleTaskPrompt(fields map[string]any) string {
	prompt, _ := fields["prompt"].(string)
	if strings.TrimSpace(prompt) == "" {
		// Ark keeps the prompt as a text item of its content list.
		for _, item := range consoleTaskList(fields["content"]) {
			if item["type"] == "text" {
				prompt, _ = item["text"].(string)
				break
			}
		}
	}
	prompt = strings.TrimSpace(prompt)
	if runes := []rune(prompt); len(runes) > consoleTaskPromptMax {
		prompt = string(runes[:consoleTaskPromptMax]) + "…"
	}
	return prompt
}

// consoleTaskSpec reads the request's shape. The stored request is either the
// API's own (seconds, aspect_ratio, input_references, frame_images) or the
// body sent to the provider (duration, size, *_urls, image_with_roles, or
// Ark's content list), so both spellings are read.
func consoleTaskSpec(fields map[string]any) dto.ConsoleTaskSpec {
	spec := dto.ConsoleTaskSpec{
		Seconds:     consoleTaskInt(fields["seconds"]),
		Resolution:  consoleTaskString(fields, "resolution"),
		AspectRatio: consoleTaskString(fields, "aspect_ratio", "ratio"),
	}
	if spec.Seconds == 0 {
		spec.Seconds = consoleTaskInt(fields["duration"])
	}
	if size := consoleTaskString(fields, "size"); size != "" {
		if isPixelSize(size) {
			if spec.Resolution == "" {
				spec.Resolution = size
			}
		} else if spec.AspectRatio == "" {
			spec.AspectRatio = size
		}
	}
	spec.Images = consoleTaskInt(fields["n"])
	if audio, ok := fields["generate_audio"].(bool); ok {
		spec.Audio = &audio
	}
	for _, item := range consoleTaskList(fields["input_references"]) {
		switch kind, _ := item["type"].(string); kind {
		case "video":
			spec.ReferenceVideos++
		case "audio":
			spec.ReferenceAudios++
		default:
			spec.ReferenceImages++
		}
	}
	spec.Frames += len(consoleTaskList(fields["frame_images"]))
	spec.ReferenceImages += consoleTaskCount(fields["image_urls"])
	spec.ReferenceVideos += consoleTaskCount(fields["video_urls"])
	spec.ReferenceAudios += consoleTaskCount(fields["audio_urls"])
	for _, item := range consoleTaskList(fields["image_with_roles"]) {
		if role, _ := item["role"].(string); role == "first_frame" || role == "last_frame" {
			spec.Frames++
		} else {
			spec.ReferenceImages++
		}
	}
	for _, item := range consoleTaskList(fields["content"]) {
		role, _ := item["role"].(string)
		switch kind, _ := item["type"].(string); {
		case kind == "image_url" && (role == "first_frame" || role == "last_frame"):
			spec.Frames++
		case kind == "image_url":
			spec.ReferenceImages++
		case kind == "video_url":
			spec.ReferenceVideos++
		case kind == "audio_url":
			spec.ReferenceAudios++
		}
	}
	return spec
}

// consoleTaskReferenceURLs lists the request's reference images (frames
// included) in the order given, in both the API's and the providers'
// spellings. Only http(s) links are kept: a data URI would bloat the row.
func consoleTaskReferenceURLs(fields map[string]any) []string {
	out := []string{}
	add := func(value any) {
		url, _ := value.(string)
		if nested, ok := value.(map[string]any); ok {
			url, _ = nested["url"].(string)
		}
		url = strings.TrimSpace(url)
		lower := strings.ToLower(url)
		if len(out) < consoleTaskReferenceMax && (strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")) {
			out = append(out, url)
		}
	}
	for _, item := range consoleTaskList(fields["input_references"]) {
		if kind, _ := item["type"].(string); kind != "video" && kind != "audio" {
			add(item["url"])
		}
	}
	if raw, ok := fields["frame_images"].([]any); ok {
		for _, item := range raw {
			add(item)
		}
	}
	if raw, ok := fields["image_urls"].([]any); ok {
		for _, item := range raw {
			add(item)
		}
	}
	for _, item := range consoleTaskList(fields["image_with_roles"]) {
		add(item["url"])
	}
	for _, item := range consoleTaskList(fields["content"]) {
		if item["type"] == "image_url" {
			add(item["image_url"])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isPixelSize(value string) bool {
	parts := strings.Split(strings.ToLower(value), "x")
	if len(parts) != 2 {
		return false
	}
	_, errW := strconv.Atoi(parts[0])
	_, errH := strconv.Atoi(parts[1])
	return errW == nil && errH == nil
}

func consoleTaskList(value any) []map[string]any {
	raw, _ := value.([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if fields, ok := item.(map[string]any); ok {
			out = append(out, fields)
		}
	}
	return out
}

func consoleTaskCount(value any) int {
	raw, _ := value.([]any)
	return len(raw)
}

func consoleTaskString(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := fields[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func consoleTaskInt(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}
