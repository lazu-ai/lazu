package helper

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/logger"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// streamFlushCoalescerKey holds the *streamFlushCoalescer of the stream
// scanner serving this request, if any.
const streamFlushCoalescerKey = "lazu_stream_flush_coalescer"

// streamFlushCoalescer lets the stream scanner hold back flushes while more
// upstream events are already buffered: those are written straight after, so
// one flush can carry them all. Accessed only under the scanner's write lock.
type streamFlushCoalescer struct {
	deferring bool // the event being handled has more buffered behind it
	pending   bool // a write is waiting for a flush
}

func FlushWriter(c *gin.Context) error {
	if c.Writer == nil {
		return nil
	}
	if value, ok := c.Get(streamFlushCoalescerKey); ok {
		if coalescer, _ := value.(*streamFlushCoalescer); coalescer != nil {
			if coalescer.deferring {
				coalescer.pending = true
				return nil
			}
			coalescer.pending = false
		}
	}
	if flusher, ok := c.Writer.(http.Flusher); ok {
		flusher.Flush()
		return nil
	}
	return errors.New("streaming error: flusher not found")
}

func SetEventStreamHeaders(c *gin.Context) {
	// 检查是否已经设置过头部
	if _, exists := c.Get("event_stream_headers_set"); exists {
		return
	}

	// 设置标志，表示头部已经设置过
	c.Set("event_stream_headers_set", true)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
}

// ClaudeFrame writes one Messages stream event: the upstream's frame as it
// came, with the answering model renamed to the one the client asked for.
func ClaudeFrame(c *gin.Context, eventType string, frame []byte) {
	if eventType == "message_start" {
		// the only Messages event that names the model
		frame = service.RestorePublicModel(c, frame)
	}
	c.Render(-1, CustomEvent{Data: fmt.Sprintf("event: %s\n", eventType)})
	c.Render(-1, CustomEvent{Data: "data: " + string(frame)})
	_ = FlushWriter(c)
}

func ResponseChunkData(c *gin.Context, resp dto.ResponsesStreamResponse, data string) {
	c.Render(-1, CustomEvent{Data: fmt.Sprintf("event: %s\n", resp.Type)})
	c.Render(-1, CustomEvent{Data: fmt.Sprintf("data: %s", service.RestorePublicModelString(c, data))})
	_ = FlushWriter(c)
}

func StringData(c *gin.Context, str string) error {
	//str = strings.TrimPrefix(str, "data: ")
	//str = strings.TrimSuffix(str, "\r")
	c.Render(-1, CustomEvent{Data: "data: " + service.RestorePublicModelString(c, str)})
	_ = FlushWriter(c)
	return nil
}

func PingData(c *gin.Context) error {
	if _, err := c.Writer.Write([]byte(": PING\n\n")); err != nil {
		return err
	}
	return FlushWriter(c)
}

func ObjectData(c *gin.Context, object interface{}) error {
	if object == nil {
		return errors.New("object is nil")
	}
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	return StringData(c, string(jsonData))
}

func Done(c *gin.Context) {
	_ = StringData(c, "[DONE]")
}

func WssString(c *gin.Context, ws *websocket.Conn, str string) error {
	if ws == nil {
		logger.LogError(c, "websocket connection is nil")
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", str))
	return ws.WriteMessage(1, []byte(str))
}

func WssObject(c *gin.Context, ws *websocket.Conn, object interface{}) error {
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	if ws == nil {
		logger.LogError(c, "websocket connection is nil")
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", jsonData))
	return ws.WriteMessage(1, jsonData)
}

func WssError(c *gin.Context, ws *websocket.Conn, openaiError types.OpenAIError) {
	if ws == nil {
		return
	}
	errorObj := &dto.RealtimeEvent{
		Type:    "error",
		EventId: GetLocalRealtimeID(c),
		Error:   &openaiError,
	}
	_ = WssObject(c, ws, errorObj)
}

func GetResponseID(c *gin.Context) string {
	return common.GenerateChatCompletionID()
}

func GetLocalRealtimeID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("evt_%s", logID)
}

func GenerateFinalUsageResponse(id string, createAt int64, model string, usage dto.Usage) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices:           make([]dto.ChatCompletionsStreamResponseChoice, 0),
		Usage:             &usage,
	}
}
