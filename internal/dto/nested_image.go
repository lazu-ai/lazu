package dto

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

// NestedImage selects the request dialect only on explicitly configured
// routes. A gateway model name alone is never enough to select a dialect.
func (s ChannelOtherSettings) NestedImage(name string) MediaTaskRule {
	for _, r := range s.MediaTasks {
		if r.Model == name && r.ImageProfile != "" {
			return r
		}
	}
	return MediaTaskRule{}
}
func (r MediaTaskRule) FixedImage() bool { return strings.HasSuffix(r.ImageProfile, "-ext") }
func (r MediaTaskRule) validImageProfile() bool {
	if r.ImageProfile == "" {
		return true
	}
	return (r.Endpoint == "image" || r.Endpoint == "edit") && r.StatusPath != "" && r.DebitUSDPath == "data.cost" && r.RefundUSDPath == "" && slices.Contains([]string{"flash-lite", "flash", "banana-2.1", "banana-3"}, strings.TrimSuffix(r.ImageProfile, "-ext"))
}

type NestedImageRequest struct {
	Model       string   `json:"model"`
	Prompt      string   `json:"prompt"`
	Size        string   `json:"size,omitempty"`
	Aspect      string   `json:"aspect_ratio,omitempty"`
	Resolution  string   `json:"resolution,omitempty"`
	N           uint     `json:"n"`
	Images      []string `json:"image_urls,omitempty"`
	Mask        string   `json:"mask_url,omitempty"`
	Thinking    string   `json:"thinking_level,omitempty"`
	Media       string   `json:"media_resolution,omitempty"`
	Background  string   `json:"background,omitempty"`
	Output      string   `json:"output_format,omitempty"`
	System      string   `json:"system_instruction,omitempty"`
	Search      bool     `json:"google_search,omitempty"`
	ImageSearch bool     `json:"google_image_search,omitempty"`
	SearchExt   bool     `json:"image_search,omitempty"`
	Moderate    bool     `json:"nsfw_check,omitempty"`
}

func imageFile(f *multipart.FileHeader) (string, error) {
	if f.Size <= 0 || f.Size > 20<<20 {
		return "", errors.New("invalid reference size")
	}
	h, err := f.Open()
	if err != nil {
		return "", err
	}
	defer h.Close()
	data, err := io.ReadAll(io.LimitReader(h, 20<<20+1))
	if err != nil || len(data) > 20<<20 {
		return "", errors.New("invalid image file")
	}
	mime := http.DetectContentType(data)
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp"}, mime) {
		return "", errors.New("unsupported image type")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}
func validImageSource(s string, limit int) bool {
	if strings.HasPrefix(s, "data:image/") {
		prefix, b, ok := strings.Cut(s, ";base64,")
		if !ok || !slices.Contains([]string{"data:image/png", "data:image/jpeg", "data:image/webp"}, prefix) || len(b) == 0 || base64.StdEncoding.DecodedLen(len(b)) > limit+2 {
			return false
		}
		n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(b)))
		return err == nil && n > 0 && n <= int64(limit)
	}
	u, err := url.Parse(s)
	return err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http")
}

func (rule MediaTaskRule) ConvertNestedImage(r ImageRequest, form *multipart.Form, edit bool) (NestedImageRequest, error) {
	out := NestedImageRequest{Model: r.Model, Prompt: r.Prompt, N: max(r.N, 1), Size: strings.ToLower(r.Size)}
	bad := func(field string) (NestedImageRequest, error) {
		return NestedImageRequest{}, fmt.Errorf("invalid or unsupported image parameter: %s", field)
	}
	profile := strings.TrimSuffix(rule.ImageProfile, "-ext")
	fixed := rule.FixedImage()
	advanced := profile == "banana-3"
	if strings.TrimSpace(r.Prompt) == "" {
		return bad("prompt")
	}
	if out.N > 4 || out.N > 1 && (fixed || profile == "flash") {
		return bad("n")
	}
	if r.Quality != "" && r.Quality != "auto" && r.Quality != "standard" || r.Stream || r.LayerDecomposition || r.Watermark != nil || len(r.Style)+len(r.OutputCompression)+len(r.Moderation)+len(r.PartialImages)+len(r.ExtraFields)+len(r.OptimizePromptOptions) > 0 || r.SequentialImageGeneration != "" || r.SequentialImageGenerationOptions != nil {
		return bad("image options")
	}
	if !slices.Contains([]string{"", "url", "b64_json"}, r.ResponseFormat) {
		return bad("response_format")
	}
	extra := make(map[string]json.RawMessage)
	for k, v := range r.Extra {
		extra[k] = v
	}
	if len(r.Background) > 0 {
		extra["background"] = r.Background
	}
	if len(r.OutputFormat) > 0 {
		extra["output_format"] = r.OutputFormat
	}
	if len(r.Image) > 0 {
		if extra["image_urls"] != nil {
			return bad("image_urls")
		}
		extra["image_urls"] = r.Image
	}
	if form != nil {
		for key, vals := range form.Value {
			if len(vals) != 1 {
				return bad(key)
			}
			switch key {
			case "model", "prompt", "size", "quality", "response_format", "n", "stream":
				continue
			case "google_search", "google_image_search", "image_search", "nsfw_check":
				extra[key] = json.RawMessage(vals[0])
			default:
				extra[key], _ = json.Marshal(vals[0])
			}
		}
		var bytes int64
		for _, files := range form.File {
			for _, f := range files {
				bytes += f.Size
				if bytes > 60<<20 {
					return bad("reference size")
				}
			}
		}
		for key, files := range form.File {
			if key != "image" && key != "image[]" && key != "mask" || len(files) > 14 {
				return bad(key)
			}
			if key == "mask" && len(files) != 1 {
				return bad(key)
			}
			if key != "mask" && len(out.Images) > 0 {
				return bad(key)
			}
			for _, f := range files {
				src, err := imageFile(f)
				if err != nil {
					return bad(key)
				}
				if key == "mask" {
					out.Mask = src
				} else {
					out.Images = append(out.Images, src)
				}
			}
		}
	}
	var aspect string
	for key, raw := range extra {
		var dst any
		switch key {
		case "image_urls":
			if len(out.Images) > 0 {
				return bad(key)
			}
			var one string
			if json.Unmarshal(raw, &one) == nil {
				out.Images = []string{one}
				continue
			}
			dst = &out.Images
		case "resolution":
			dst = &out.Resolution
		case "aspect_ratio":
			dst = &aspect
		case "background":
			dst = &out.Background
		case "output_format":
			dst = &out.Output
		case "system_instruction":
			dst = &out.System
		case "thinking_level":
			dst = &out.Thinking
		case "media_resolution":
			dst = &out.Media
		case "mask", "mask_url":
			if out.Mask != "" {
				return bad(key)
			}
			dst = &out.Mask
		case "google_search":
			dst = &out.Search
		case "google_image_search", "image_search":
			if extra["image_search"] != nil && extra["google_image_search"] != nil {
				return bad(key)
			}
			dst = &out.ImageSearch
		case "nsfw_check":
			dst = &out.Moderate
		default:
			return bad(key)
		}
		if string(raw) == "null" || json.Unmarshal(raw, dst) != nil {
			return bad(key)
		}
	}
	if aspect != "" {
		if out.Size != "" && out.Size != aspect {
			return bad("aspect_ratio")
		}
		out.Size = aspect
	}
	out.Resolution = strings.ToUpper(out.Resolution)
	if tier, ok := map[string]string{"512x512": "0.5K", "1024x1024": "1K", "2048x2048": "2K", "4096x4096": "4K"}[out.Size]; ok {
		if out.Resolution != "" && out.Resolution != tier {
			return bad("resolution")
		}
		out.Resolution = tier
		out.Size = "1:1"
	}
	out.Size = strings.ReplaceAll(out.Size, "x", ":")
	extreme := slices.Contains([]string{"1:4", "4:1", "1:8", "8:1"}, out.Size)
	if !slices.Contains([]string{"", "auto", "1:1", "3:2", "2:3", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9"}, out.Size) && (!extreme || profile == "flash-lite") {
		return bad("size")
	}
	switch out.Resolution {
	case "", "1K":
	case "0.5K":
		if profile != "flash" {
			return bad("resolution")
		}
	case "2K", "4K":
		if profile == "flash-lite" || extreme && fixed && !advanced {
			return bad("resolution")
		}
	default:
		return bad("resolution")
	}
	if len(out.Images) > 14 || edit && len(out.Images) == 0 {
		return bad("image_urls")
	}
	limit := 20 << 20
	if advanced && fixed {
		limit = 10 << 20
	}
	total := 0
	for _, s := range out.Images {
		total += len(s)
		if total > 80<<20 || !validImageSource(s, limit) {
			return bad("image_urls")
		}
	}
	if !advanced && (out.Mask != "" || out.Thinking != "" || out.Media != "" || out.Background != "" || out.Output != "" || out.System != "") {
		return bad("advanced options")
	}
	if out.Mask != "" && (fixed || !validImageSource(out.Mask, 20<<20) || len(out.Images) == 0 || out.Size != "" || out.Background != "" || out.Search || out.ImageSearch || out.Resolution == "4K") {
		return bad("mask")
	}
	if (out.Search || out.ImageSearch) && (profile != "flash" && !advanced || out.N != 1) || out.ImageSearch && !out.Search && !(advanced && fixed) {
		return bad("google_search")
	}
	if !slices.Contains([]string{"", "minimal", "medium", "high"}, out.Thinking) || utf8.RuneCountInString(out.System) > 20000 {
		return bad("thinking_level or system_instruction")
	}
	if !slices.Contains([]string{"", "low", "medium", "high", "ultra_high"}, out.Media) || out.Media != "" && len(out.Images) == 0 {
		return bad("media_resolution")
	}
	if out.Output == "jpg" {
		out.Output = "jpeg"
	}
	if !slices.Contains([]string{"", "png", "jpeg"}, out.Output) || !slices.Contains([]string{"", "auto", "opaque", "transparent"}, out.Background) || out.Background == "transparent" && out.Output == "jpeg" {
		return bad("background or output_format")
	}
	if advanced && fixed {
		out.Aspect, out.Size = out.Size, ""
		out.SearchExt, out.ImageSearch = out.ImageSearch, false
	}
	return out, nil
}
