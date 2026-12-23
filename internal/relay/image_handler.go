package relay

import (
	"bytes"
	"fmt"
	"io"
	"net/http"

	"github.com/lazu-ai/lazu/internal/relay/channel"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/relay/helper"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"

	"github.com/gin-gonic/gin"
)

func PrepareImageRequest(c *gin.Context, info *relaycommon.RelayInfo) (channel.BaseAdaptor, io.Reader, *types.LazuError) {
	info.InitChannelMeta(c)

	imageReq, ok := info.Request.(*dto.ImageRequest)
	if !ok {
		return nil, nil, types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected dto.ImageRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := DeepCopy(imageReq)
	if err != nil {
		return nil, nil, types.NewError(fmt.Errorf("failed to copy request to ImageRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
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
	imageConverter, lazuErr := requireImageRequestConverter(adaptor, info)
	if lazuErr != nil {
		return nil, nil, lazuErr
	}

	var requestBody io.Reader

	if dto.IsSeedream(request.Model) && len(info.ParamOverride) > 0 {
		return nil, nil, types.NewError(fmt.Errorf("Seedream request overrides are unsupported because they alter reserved image usage"), types.ErrorCodeChannelParamOverrideInvalid, types.ErrOptionWithSkipRetry())
	}
	convertedRequest, err := imageConverter.ConvertImageRequest(c, info, *request)
	if err != nil {
		if info.ChannelOtherSettings.NestedImage(info.OriginModelName).ImageProfile != "" {
			return nil, nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		return nil, nil, types.NewError(err, types.ErrorCodeConvertRequestFailed)
	}

	switch converted := convertedRequest.(type) {
	case *bytes.Buffer:
		requestBody = converted
	default:
		jsonData, err := common.Marshal(convertedRequest)
		if err != nil {
			return nil, nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// apply param override
		if len(info.ParamOverride) > 0 {
			jsonData, err = relaycommon.ApplyParamOverride(jsonData, info.ParamOverride)
			if err != nil {
				return nil, nil, types.NewError(err, types.ErrorCodeChannelParamOverrideInvalid, types.ErrOptionWithSkipRetry())
			}
		}

		requestBody = bytes.NewBuffer(jsonData)
	}

	return adaptor, requestBody, nil
}

func ImageHelper(c *gin.Context, info *relaycommon.RelayInfo) (lazuErr *types.LazuError) {
	adaptor, requestBody, lazuErr := PrepareImageRequest(c, info)
	if lazuErr != nil {
		return lazuErr
	}
	statusCodeMappingStr := c.GetString("status_code_mapping")

	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewError(err, types.ErrorCodeAPIConnectionError)
	}

	usage, lazuErr := receiveHTTP(c, info, adaptor, resp)
	if lazuErr != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(lazuErr, statusCodeMappingStr)
		return lazuErr
	}

	request, ok := info.Request.(*dto.ImageRequest)
	if !ok || request == nil {
		return types.NewError(fmt.Errorf("missing image request"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	count := 0
	if usage != nil && usage.GeneratedImages != nil {
		count = *usage.GeneratedImages
	}
	if usage != nil && usage.ImageUsage != nil {
		count = len(usage.ImageUsage.Outputs)
	}
	quality := "standard"
	if request.Quality == "hd" {
		quality = "hd"
	}

	var logContent string

	if len(request.Size) > 0 {
		logContent = fmt.Sprintf("大小 %s, 品质 %s, 张数 %d", request.Size, quality, count)
	}

	postConsumeQuota(c, info, usage, logContent)
	return nil
}
