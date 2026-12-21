package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/google/uuid"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
)

type fingerprintBank struct {
	detector interface {
		Analyze([]lmfpd.Output, bool) (*lmfpd.Analysis, error)
	}
	ids   map[string]bool
	built string
}

var fingerprintBanks sync.Map // configured directory -> sync.OnceValues loader

func configuredFingerprintBank() (*fingerprintBank, error) {
	dir := common.AppConfig.SourceChecks.FingerprintBankDir
	if dir == "" {
		return nil, nil
	}
	load, _ := fingerprintBanks.LoadOrStore(dir, sync.OnceValues(func() (*fingerprintBank, error) {
		bank, err := loadFingerprintBank(dir)
		if err != nil {
			common.SysError("fingerprint bank: " + err.Error())
		}
		return bank, err
	}))
	return load.(func() (*fingerprintBank, error))()
}

func loadFingerprintBank(dir string) (bank *fingerprintBank, err error) {
	// A local absolute path can never select the SDK's URL/cache mode.
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if recover() != nil {
			bank = nil
			err = errors.New("invalid fingerprint bank")
		}
	}()
	detector, err := lmfpd.Load(context.Background(), lmfpd.LoadOptions{Sources: []string{path}})
	if err != nil {
		return nil, err
	}
	// The detector exposes its build date but no membership lookup.
	var index struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	raw, err := os.ReadFile(filepath.Join(path, "unified_bank.json"))
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &index); err != nil {
		return nil, err
	}
	b := &fingerprintBank{detector: detector, ids: make(map[string]bool), built: detector.BuiltAt()}
	for _, m := range index.Models {
		b.ids[m.ID] = true
	}
	if len(b.ids) < 2 || b.built == "" || len(b.built) > 32 {
		return nil, errors.New("invalid fingerprint bank metadata")
	}
	return b, nil
}

var fingerprintAliases = map[string]string{
	"qwen3.8-max":               "qwen3.8-max-0902",
	"claude-haiku-4-5-20251001": "claude-haiku-4.5",
}
var fingerprintVersion = regexp.MustCompile(`^(claude-.+-[0-9])-([0-9])$`)

func (b *fingerprintBank) fingerprintReferenceID(modelName string) (string, bool) {
	if b.ids[modelName] {
		return modelName, true
	}
	if id := fingerprintVersion.ReplaceAllString(modelName, "$1.$2"); b.ids[id] {
		return id, true
	}
	if id := fingerprintAliases[modelName]; id != "" && b.ids[id] {
		return id, true
	}
	return "", false
}

type fingerprintRank struct {
	Rank    int     `json:"rank"`
	ID      string  `json:"id"`
	Score   float64 `json:"score"`
	Claimed bool    `json:"claimed"`
}

type fingerprintAnswer struct {
	Language   string `json:"language"`
	Valid      int    `json:"valid"`
	Expected   int    `json:"expected"`
	DurationMS int64  `json:"duration_ms"`
}

type fingerprintEvidence struct {
	Ranking []fingerprintRank   `json:"ranking"`
	Answers []fingerprintAnswer `json:"answers"`
}

const fingerprintPrompts = 3

// GenerateChallenges omits language. Match the invariant final instruction
// from sdk/go/v0.4.0/templates.json and leave unfamiliar prompts unlabelled.
func fingerprintLanguage(prompt string) string {
	for suffix, lang := range fingerprintEndings {
		if strings.HasSuffix(prompt, suffix) {
			return lang
		}
	}
	return ""
}

var fingerprintEndings = map[string]string{
	"序列前重复数量、范围或任务说明。": "zh",
	"re the sequence.": "en",
	"の説明を繰り返さないでください。": "ja",
	"과제 설명을 반복하지 마세요.": "ko",
	"ant la séquence.": "fr",
	" или инструкции.": "ru",
	"n vor der Folge.": "de",
	"de la secuencia.": "es",
	"es da sequência.": "pt",
	" della sequenza.": "it",
	"dẫn trước chuỗi.": "vi",
}

// Only the gap uses closed-set calibration. The saved scores are raw rankings.
func fingerprintVerdict(ref string, first, confirm *lmfpd.Analysis, margin float64) (state, reason string, needsConfirmation bool) {
	scored := func(a *lmfpd.Analysis) bool {
		return a != nil && a.Decision == "scored" && a.UsedOutputs == fingerprintPrompts && len(a.Results) >= 2
	}
	if !scored(first) {
		return model.FingerprintInconclusive, "few_answers", false
	}
	top, next := first.Results[0], first.Results[1]
	if top.Model == ref {
		if top.Probability != nil && next.Probability != nil && *top.Probability-*next.Probability >= margin {
			return model.FingerprintConsistent, "", false
		}
		return model.FingerprintInconclusive, "close_margin", false
	}
	if scored(confirm) && confirm.Results[0].Model != ref {
		return model.FingerprintInconsistent, "", false
	}
	return model.FingerprintInconclusive, "unconfirmed", confirm == nil
}

func fingerprintRequest(name, endpoint, prompt string, limit uint) dto.Request {
	if constant.EndpointType(endpoint) == constant.EndpointTypeOpenAIResponse {
		input, _ := json.Marshal(prompt)
		return &dto.OpenAIResponsesRequest{Model: name, Input: input, MaxOutputTokens: limit}
	}
	return &dto.GeneralOpenAIRequest{Model: name, Messages: []dto.Message{{Role: "user", Content: prompt}}, MaxTokens: limit}
}

func fingerprintDailyBudgetUSD() float64 {
	if limit := common.AppConfig.SourceChecks.FingerprintDailyBudgetUSD; limit != nil {
		return *limit
	}
	return channelProbeDailyBudgetUSD()
}

// A round reserves three maximum-length completions and an allowance for
// multilingual instructions. Charge only requests actually attempted.
func fingerprintCost(cell model.RouteObservationCell) float64 {
	const promptTokens = 512
	price := func(request, input, output *float64) float64 {
		return max(0, derefPrice(request)+(promptTokens*derefPrice(input)+float64(common.AppConfig.SourceChecks.FingerprintMaxOutputTokens)*derefPrice(output))/1e6)
	}
	if p, ok := model.GetActiveProviderCostPrice(cell.ModelName, cell.ChannelId); ok {
		return price(p.RequestUSD, p.InputPerMtok, p.OutputPerMtok)
	}
	if p, ok := model.GetActiveModelSellPrice(cell.ModelName, cell.Lane); ok {
		return price(p.RequestUSD, p.InputPerMtok, p.OutputPerMtok)
	}
	return channelProbeFallbackCostUSD
}

var (
	errFingerprintBusy        = errors.New("fingerprint check already running")
	errFingerprintBudget      = errors.New("daily probe budget reached")
	errFingerprintUnavailable = errors.New("fingerprint check unavailable for this route")
	errFingerprintFresh       = errors.New("fingerprint check no longer due")
)

type fingerprintRound struct {
	fingerprintEvidence
	analysis    *lmfpd.Analysis
	localReason string
}

func (b *fingerprintBank) round(ctx context.Context, target observationTarget, check *model.RouteFingerprintCheck, price float64) (round fingerprintRound, err error) {
	prompts, err := lmfpd.GenerateChallenges(fingerprintPrompts)
	if err != nil {
		return round, err
	}
	budget := fingerprintDailyBudgetUSD()
	day := channelProbeUTCDate(time.Now())
	if budget == 0 {
		return round, errFingerprintBudget
	}
	reserved, err := model.ReserveFingerprintBudget(day, budget, price*fingerprintPrompts)
	if err != nil {
		return round, err
	}
	if !reserved {
		return round, errFingerprintBudget
	}
	unused := fingerprintPrompts
	defer func() {
		if unused > 0 && budget > 0 && price > 0 {
			err = errors.Join(err, model.ReleaseFingerprintBudget(day, float64(unused)*price))
		}
	}()
	outputs := make([]lmfpd.Output, 0, fingerprintPrompts)
	for _, p := range prompts {
		if ctx.Err() != nil {
			return round, ctx.Err()
		}
		req := fingerprintRequest(check.ModelName, target.endpointType, p.Prompt, uint(common.AppConfig.SourceChecks.FingerprintMaxOutputTokens))
		start := time.Now()
		result := testChannelForLaneWithRequest(ctx, target.channel, check.ModelName, target.endpointType, check.Lane, false, req)
		answer := fingerprintAnswer{Expected: p.ExpectedCount, Language: fingerprintLanguage(p.Prompt), DurationMS: time.Since(start).Milliseconds()}
		var text string
		if result.providerAttempted {
			unused--
			check.CostUSD += price
			if check.Skipped {
				var reply struct {
					Model string `json:"model"`
				}
				_ = json.Unmarshal(result.body, &reply)
				rawModel := []rune(strings.ReplaceAll(reply.Model, "\x00", ""))
				check.ReturnedModel = string(rawModel[:min(255, len(rawModel))])
			}
			check.Skipped = false
			if result.localErr == nil && result.lazuErr == nil {
				text, _ = parseObservationReply(result.body)
			}
		} else if round.localReason == "" {
			if result.localErr != nil {
				round.localReason = result.localErr.Error()
			} else if result.lazuErr != nil {
				round.localReason = result.lazuErr.Error()
			}
		}
		answer.Valid = len(lmfpd.ParseNumbers(text))
		round.Answers = append(round.Answers, answer)
		outputs = append(outputs, lmfpd.Output{Text: text, ExpectedCount: p.ExpectedCount})
	}
	round.analysis, err = b.detector.Analyze(outputs, true)
	if err != nil {
		return round, err
	}
	for i, r := range round.analysis.Results {
		claimed := r.Model == check.ReferenceID
		if i < 4 || claimed {
			round.Ranking = append(round.Ranking, fingerprintRank{i + 1, r.Model, r.Score, claimed})
		}
	}
	return round, nil
}

func fingerprintDue(r model.FingerprintRoute, now time.Time) bool {
	if r.LastAttempt != nil && (r.CheckedAt == nil || r.LastAttempt.After(*r.CheckedAt)) && now.Sub(*r.LastAttempt) < observationRetryAfter {
		return false
	}
	return r.CheckedAt == nil || now.Sub(*r.CheckedAt) >= time.Duration(common.AppConfig.SourceChecks.FingerprintEveryHours)*time.Hour
}

// A zero dueAt denotes a manual check. Re-read eligibility under the lease
// so a queued replica cannot repeat a check just completed by its peer.
func runFingerprintCheck(ctx context.Context, b *fingerprintBank, cell model.RouteObservationCell, dueAt time.Time) (check model.RouteFingerprintCheck, err error) {
	ref, ok := b.fingerprintReferenceID(cell.ModelName)
	if !ok || !model.FingerprintTableReady() {
		return check, errFingerprintUnavailable
	}
	key, token, now := "fingerprint\x1f"+cell.Key(), uuid.NewString(), time.Now().UTC()
	claimed, err := model.ClaimChannelProbeContext(ctx, key, token, now, now.Add(2*fingerprintPrompts*channelProbeClaimLease()))
	if err != nil {
		return check, err
	}
	if !claimed {
		return check, errFingerprintBusy
	}
	defer func() { err = errors.Join(err, model.ReleaseChannelProbeClaim(key, token)) }()
	rows, err := model.LoadFingerprintRoutes(&cell)
	if err != nil {
		return check, err
	}
	if len(rows) == 0 {
		return check, errFingerprintUnavailable
	}
	route := rows[0]
	if !dueAt.IsZero() && !fingerprintDue(route, dueAt) {
		return check, errFingerprintFresh
	}
	ch, err := model.GetChannelById(cell.ChannelId, true)
	if err != nil {
		return check, err
	}
	check = model.RouteFingerprintCheck{ChannelId: cell.ChannelId, Lane: cell.Lane, ModelName: cell.ModelName, ReferenceID: ref, BankBuiltAt: b.built, State: model.FingerprintInconclusive, Skipped: true}
	endpoint, reason := observationNotApplicable(ch, cell.ModelName, "fingerprint")
	if reason == "" && constant.EndpointType(endpoint) != constant.EndpointTypeDecisions {
		target := observationTarget{cell: cell, channel: ch, endpointType: endpoint}
		price := fingerprintCost(cell)
		first, runErr := b.round(ctx, target, &check, price)
		if runErr != nil && len(first.Answers) == 0 {
			return check, runErr
		}
		reason = first.localReason
		margin := common.AppConfig.SourceChecks.FingerprintMinMargin
		state, verdictReason, confirm := fingerprintVerdict(ref, first.analysis, nil, margin)
		evidence := first
		if confirm {
			second, secondErr := b.round(ctx, target, &check, price)
			runErr = errors.Join(runErr, secondErr)
			state, verdictReason, _ = fingerprintVerdict(ref, first.analysis, second.analysis, margin)
			if len(second.Answers) > 0 {
				evidence = second
			}
		}
		check.State, check.Reason = state, verdictReason
		if evidence.analysis != nil {
			check.ValidAnswers = evidence.analysis.UsedOutputs
		}
		for _, rank := range evidence.Ranking {
			switch rank.Rank {
			case 1:
				check.ClosestID = rank.ID
			case 2:
				check.RunnerUpID = rank.ID
			}
			if rank.Claimed {
				check.ClaimedRank = rank.Rank
			}
		}
		detail, marshalErr := json.Marshal(evidence.fingerprintEvidence)
		if marshalErr != nil {
			return check, marshalErr
		}
		check.Detail = string(detail)
		err = runErr
	}
	check.CheckedAt = time.Now().UTC()
	if saveErr := model.CoreDB().Create(&check).Error; saveErr != nil {
		return check, errors.Join(err, saveErr)
	}
	// A scheduled skip only advances the retry clock. A manual caller also
	// needs to know why no evidence was collected, even with older results.
	if dueAt.IsZero() && check.Skipped && err == nil {
		if reason == "" {
			reason = "No supported text request for this route"
		}
		return check, types.Err(types.ErrorCodeChannelTestNotSent, types.D{"reason": common.MaskSensitiveInfo(reason)})
	}
	if check.State == model.FingerprintInconsistent && route.State != check.State {
		mail := common.Mail{Title: "模型指纹不一致", Lead: fmt.Sprintf("模型 %s 在线路 %s 的渠道 #%d 连续两轮与参考不一致，最近一轮最接近 %s。请复核渠道映射和上游返回。", cell.ModelName, cell.Lane, cell.ChannelId, check.ClosestID)}
		err = errors.Join(err, sendFingerprintAlert(ctx, key, mail))
	}
	return check, err
}

func sendFingerprintAlert(ctx context.Context, key string, mail common.Mail) error {
	const cooldown = 6 * time.Hour
	if common.RedisEnabled && common.RDB != nil {
		return service.SendLeasedOpsMail(ctx, key, cooldown, mail.Title, mail)
	}
	// Redis is optional. Use the same cross-replica lease as the probe itself
	// on installations without it, retaining the cooldown only on success.
	key = "alert:" + key
	token, now := uuid.NewString(), time.Now().UTC()
	claimed, err := model.ClaimChannelProbeContext(ctx, key, token, now, now.Add(cooldown))
	if err != nil || !claimed {
		return err
	}
	if err = service.SendOpsMail(mail.Title, mail); err != nil {
		return errors.Join(err, model.ReleaseChannelProbeClaim(key, token))
	}
	return nil
}

func RunFingerprintSweep(ctx context.Context, now time.Time) (result ChannelProbeSweepResult, err error) {
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	b, _ := configuredFingerprintBank()
	if b == nil || !model.FingerprintTableReady() {
		return result, nil
	}
	if fingerprintDailyBudgetUSD() == 0 {
		result.BudgetHit = true
		return result, nil
	}
	routes, err := model.LoadFingerprintRoutes(nil)
	if err != nil {
		return result, err
	}
	due := routes[:0]
	for _, r := range routes {
		if _, ok := b.fingerprintReferenceID(r.ModelName); ok && fingerprintDue(r, now) {
			due = append(due, r)
		}
	}
	sort.SliceStable(due, func(i, j int) bool {
		a, z := due[i].LastAttempt, due[j].LastAttempt
		return z != nil && (a == nil || a.Before(*z))
	})
	result.Considered = len(due)
	for i, r := range due {
		if ctx.Err() != nil {
			return result, errors.Join(err, ctx.Err())
		}
		if result.Probed >= common.AppConfig.SourceChecks.FingerprintMaxPerSweep {
			result.Skipped += len(due) - i
			break
		}
		check, e := runFingerprintCheck(ctx, b, r.RouteObservationCell, now)
		if check.ID != 0 {
			result.Probed++
			result.EstimatedUSD += check.CostUSD
			if check.Skipped {
				result.Skipped++
			} else if check.State == model.FingerprintInconsistent {
				result.Failures++
			}
		}
		switch {
		case errors.Is(e, errFingerprintBudget):
			result.BudgetHit = true
			result.Skipped += len(due) - i - 1
			if check.ID == 0 {
				result.Skipped++
			}
			return result, err
		case errors.Is(e, errFingerprintBusy), errors.Is(e, errFingerprintFresh), errors.Is(e, errFingerprintUnavailable):
			result.Skipped++
		case e != nil:
			return result, fmt.Errorf("fingerprint sweep: %w", e)
		}
	}
	return result, nil
}
