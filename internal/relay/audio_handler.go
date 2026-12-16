package relay

import (
	"errors"
	"fmt"
	"io"

	"github.com/lazu-ai/lazu/internal/relay/channel"

	"github.com/lazu-ai/lazu/internal/dto"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
)

func PrepareAudioRequest(c *gin.Context, info *relaycommon.RelayInfo) (channel.BaseAdaptor, io.Reader, *types.LazuError) {
	info.InitChannelMeta(c)

	audioReq, ok := info.Request.(*dto.AudioRequest)
	if !ok {
		return nil, nil, types.NewError(errors.New("invalid request type"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := DeepCopy(audioReq)
	if err != nil {
		return nil, nil, types.NewError(fmt.Errorf("failed to copy request to AudioRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return nil, nil, types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	audioConverter, lazuErr := requireAudioRequestConverter(adaptor, info)
	if lazuErr != nil {
		return nil, nil, lazuErr
	}

	ioReader, err := audioConverter.ConvertAudioRequest(c, info, *request)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}

	return adaptor, ioReader, nil
}

func AudioHelper(c *gin.Context, info *relaycommon.RelayInfo) (lazuErr *types.LazuError) {
	adaptor, requestBody, lazuErr := PrepareAudioRequest(c, info)
	if lazuErr != nil {
		return lazuErr
	}
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewError(err, types.ErrorCodeAPIConnectionError)
	}
	statusCodeMappingStr := c.GetString("status_code_mapping")

	usage, lazuErr := receiveHTTP(c, info, adaptor, resp)
	if lazuErr != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(lazuErr, statusCodeMappingStr)
		return lazuErr
	}

	postConsumeQuota(c, info, usage, "")

	return nil
}
