package service

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/pkg/billing"
	"github.com/xuri/excelize/v2"
)

var exportHeaders = map[string][2]string{
	"time": {"时间", "Time"}, "request_id": {"Request ID", "Request ID"}, "user": {"用户", "User"}, "key": {"Key", "Key"},
	"model": {"模型", "Model"}, "lane": {"线路", "Lane"}, "input_tokens": {"输入", "Input"}, "cache_read_tokens": {"缓存读取", "Cache read"},
	"cache_write_tokens": {"缓存写入", "Cache write"}, "output_tokens": {"输出", "Output"}, "cost_usd": {"实扣 USD", "Cost USD"},
	"status_code": {"状态码", "Status code"}, "retries": {"重试", "Retries"}, "duration_s": {"用时 s", "Duration s"},
	"ttft_ms": {"首字 ms", "TTFT ms"}, "output_tps": {"输出速度", "Output tokens/s"}, "channel": {"渠道", "Channel"},
	"client": {"客户端", "Client"}, "client_version": {"客户端版本", "Client version"}, "stream": {"流式", "Stream"},
	"reasoning_effort": {"推理强度", "Reasoning effort"}, "ip": {"IP", "IP"}, "country": {"国家/地区", "Country/region"},
	"session_id": {"会话 ID", "Session ID"}, "date": {"日期", "Date"}, "requests": {"请求数", "Requests"}, "failed": {"失败", "Failed"},
}

func NormalizeExportColumns(p *model.ExportParams) bool {
	if p.Content != "rows" {
		p.Columns = []string{}
		return true
	}
	input := p.Columns
	if len(input) == 0 {
		input = strings.Fields("time request_id user key model lane status_code input_tokens cache_read_tokens output_tokens duration_s cost_usd channel")
	}
	p.Columns = []string{"time"}
	for _, k := range input {
		if _, ok := exportHeaders[k]; !ok || k == "date" || k == "requests" || k == "failed" {
			return false
		}
		if p.Scope != "global" && (k == "retries" || k == "channel") {
			continue
		}
		if !slices.Contains(p.Columns, k) {
			p.Columns = append(p.Columns, k)
		}
	}
	return true
}

type exportOther struct {
	Status      int    `json:"status_code"`
	Cache       int64  `json:"cache_read_tokens"`
	Cached      int64  `json:"cached_tokens"`
	CacheTokens int64  `json:"cache_tokens"`
	Write       int64  `json:"cache_write_tokens"`
	Creation    int64  `json:"cache_creation_tokens"`
	TTFT        int    `json:"ttft_ms"`
	Span        int    `json:"answer_span_ms"`
	Effort      string `json:"reasoning_effort"`
	Attempts    int    `json:"attempts"`
	Admin       struct {
		Dispatches []json.RawMessage `json:"dispatches"`
		Channels   []json.RawMessage `json:"use_channel"`
	} `json:"admin_info"`
}

func exportMetadata(l *model.Log) exportOther {
	var m exportOther
	if l.Other != "" {
		_ = json.Unmarshal([]byte(l.Other), &m)
	}
	m.Cache = max(m.Cache, m.Cached, m.CacheTokens)
	m.Write = max(m.Write, m.Creation)
	if l.LineItems != "" {
		var items []billing.LineItem
		if json.Unmarshal([]byte(l.LineItems), &items) == nil {
			var read, write int64
			for _, item := range items {
				if item.Dimension == "cache_read" {
					read += item.Quantity
				}
				if strings.HasPrefix(item.Dimension, "cache_write") {
					write += item.Quantity
				}
			}
			if read > 0 {
				m.Cache = read
			}
			if write > 0 {
				m.Write = write
			}
		}
	}
	o := l.RoutingOutcome
	if o.CachedInputTokens != nil && m.Cache == 0 {
		m.Cache = int64(*o.CachedInputTokens)
	}
	if o.CacheWriteTokens != nil && m.Write == 0 {
		m.Write = int64(*o.CacheWriteTokens)
	}
	if o.StatusCode != nil {
		m.Status = *o.StatusCode
	}
	if o.TTFTMs != nil && m.TTFT == 0 {
		m.TTFT = *o.TTFTMs
	}
	if o.OutputSpanMs != nil && m.Span == 0 {
		m.Span = *o.OutputSpanMs
	}
	return m
}

func exportUSD(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign, digits := "", s
	if n < 0 {
		sign, digits = "-", s[1:]
	}
	if len(digits) < 7 {
		digits = strings.Repeat("0", 7-len(digits)) + digits
	}
	i := len(digits) - 6
	return sign + digits[:i] + "." + digits[i:]
}

func exportValues(l *model.Log, cols []string, loc *time.Location, lang string) []string {
	m := exportMetadata(l)
	retries := max(0, m.Attempts-1, len(m.Admin.Dispatches)-1, len(m.Admin.Channels)-1)
	if n := l.RoutingOutcome.RetryCount; n != nil {
		retries = *n
	}
	status := ""
	switch {
	case l.Type == model.LogTypeRefund || l.AmountMicrousd < 0:
		status = common.MailText(lang, "已退款", "Refunded")
	case m.Status > 0:
		status = strconv.Itoa(m.Status)
	case l.Type == model.LogTypeError:
		status = common.MailText(lang, "失败", "Failed")
	}
	ttft, tps := "", ""
	if m.TTFT > 0 {
		ttft = strconv.Itoa(m.TTFT)
	}
	if m.Span > 0 && l.CompletionTokens > 0 {
		tps = fmt.Sprintf("%.1f", float64(l.CompletionTokens)*1000/float64(m.Span))
	}
	values := map[string]string{
		"time": time.Unix(l.CreatedAt, 0).In(loc).Format(time.DateTime), "request_id": l.RequestID, "user": l.Username, "key": l.TokenName, "model": l.ModelName, "lane": l.Group,
		"input_tokens": strconv.Itoa(l.PromptTokens), "output_tokens": strconv.Itoa(l.CompletionTokens), "cache_read_tokens": strconv.FormatInt(m.Cache, 10), "cache_write_tokens": strconv.FormatInt(m.Write, 10),
		"cost_usd": exportUSD(l.AmountMicrousd.Int64()), "status_code": status, "retries": strconv.Itoa(retries), "duration_s": strconv.Itoa(l.UseTime), "ttft_ms": ttft, "output_tps": tps,
		"channel": l.ChannelName, "client": l.ClientFramework, "client_version": l.ClientVersion, "stream": strconv.FormatBool(l.IsStream), "reasoning_effort": m.Effort, "ip": l.Ip, "country": l.ClientCountry, "session_id": l.SessionID,
	}
	row := make([]string, len(cols))
	for i, key := range cols {
		row[i] = values[key]
	}
	return row
}

var errExportLimit = errors.New("too_many_rows")

type exportFile struct {
	csv      *csv.Writer
	book     *excelize.File
	sheet    *excelize.StreamWriter
	sheetRow int
	header   []string
	count    int64
}

func (w *exportFile) write(row []string) error {
	if w.csv != nil {
		for i, value := range row {
			// Prevent a user-supplied name from becoming a spreadsheet formula.
			s := strings.TrimSpace(value)
			if s != "" && strings.ContainsAny(s[:1], "=+-@") {
				if _, err := strconv.ParseFloat(s, 64); err != nil {
					row[i] = "'" + value
				}
			}
		}
		return w.csv.Write(row)
	}
	cells := make([]interface{}, len(row))
	for i, v := range row {
		cells[i] = v
	}
	w.sheetRow++
	return w.sheet.SetRow("A"+strconv.Itoa(w.sheetRow), cells)
}

func (w *exportFile) nextSheet() error {
	if w.sheet != nil {
		if err := w.sheet.Flush(); err != nil {
			return err
		}
		if _, err := w.book.NewSheet("Sheet2"); err != nil {
			return err
		}
	}
	var err error
	w.sheetRow = 0
	w.sheet, err = w.book.NewStreamWriter("Sheet" + strconv.Itoa(w.book.SheetCount))
	if err != nil {
		return err
	}
	return w.write(w.header)
}

func (w *exportFile) add(row []string) error {
	if w.count >= model.MaxUsageExportRows {
		return errExportLimit
	}
	if w.book != nil && w.count == excelize.TotalRows-1 {
		if err := w.nextSheet(); err != nil {
			return err
		}
	}
	w.count++
	return w.write(row)
}

func (w *exportFile) render(out io.Writer, j model.UsageExport, r *model.ExportReader, check func(int64) error) error {
	loc, err := time.LoadLocation(j.Timezone)
	if err != nil {
		return err
	}
	cols := j.Columns
	if j.Content != "rows" {
		cols = []string{"date"}
		if j.Content == "day_model" {
			cols = append(cols, "model")
		}
		cols = append(cols, "requests", "failed", "input_tokens", "cache_read_tokens", "output_tokens", "cost_usd")
	}
	for _, k := range cols {
		h := exportHeaders[k]
		w.header = append(w.header, common.MailText(j.Language, h[0], h[1]))
	}
	if j.Format == "csv" {
		if _, err = out.Write([]byte{0xef, 0xbb, 0xbf}); err != nil {
			return err
		}
		w.csv = csv.NewWriter(out)
		if err = w.write(w.header); err != nil {
			return err
		}
	} else {
		w.book = excelize.NewFile()
		defer w.book.Close()
		// Excelize normally buffers the final ZIP even with a StreamWriter.
		w.book.SetZipWriter(func(io.Writer) excelize.ZipWriter { return zip.NewWriter(out) })
		if err = w.nextSheet(); err != nil {
			return err
		}
	}
	if j.Content == "rows" {
		err = r.Pages(j.StartAt, j.EndAt, func(rows []model.Log) error {
			for i := range rows {
				if err := w.add(exportValues(&rows[i], cols, loc, j.Language)); err != nil {
					return err
				}
			}
			return check(w.count)
		})
	} else {
		err = j.Days(func(date string, from, to int64) error {
			totals := map[string]model.ExportTotals{}
			if j.Content == "day" {
				totals[""] = model.ExportTotals{}
			}
			add := func(t model.ExportTotals) {
				key := ""
				if j.Content == "day_model" {
					key = t.Model
				}
				a := totals[key]
				a.Requests += t.Requests
				a.Failed += t.Failed
				a.Input += t.Input
				a.Cache += t.Cache
				a.Output += t.Output
				a.Cost += t.Cost
				totals[key] = a
			}
			err := r.Summary(from, to, add, func(rows []model.Log) error {
				for i := range rows {
					l := &rows[i]
					t := model.ExportTotals{Model: l.ModelName, Requests: 1, Input: int64(l.PromptTokens), Cache: exportMetadata(l).Cache, Output: int64(l.CompletionTokens), Cost: l.AmountMicrousd.Int64()}
					if l.Type == model.LogTypeError || l.Type == model.LogTypeRefund {
						t.Failed = 1
					}
					add(t)
				}
				return check(w.count)
			})
			if err != nil {
				return err
			}
			keys := make([]string, 0, len(totals))
			for k := range totals {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				a := totals[k]
				row := []string{date}
				if j.Content == "day_model" {
					row = append(row, k)
				}
				for _, n := range []int64{a.Requests, a.Failed, a.Input, a.Cache, a.Output} {
					row = append(row, strconv.FormatInt(n, 10))
				}
				if err = w.add(append(row, exportUSD(a.Cost))); err != nil {
					return err
				}
			}
			return check(w.count)
		})
	}
	if err != nil {
		return err
	}
	if w.csv != nil {
		w.csv.Flush()
		return w.csv.Error()
	}
	return w.book.Write(io.Discard)
}
