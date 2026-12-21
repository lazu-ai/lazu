package controller

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/types"
)

type fingerprintKey struct {
	ChannelID int    `json:"channel_id" form:"channel_id" binding:"gt=0"`
	Lane      string `json:"lane" form:"lane" binding:"required"`
	Model     string `json:"model" form:"model" binding:"required"`
}

type fingerprintStatus struct {
	State     string     `json:"state"`
	CheckedAt *time.Time `json:"checked_at"`
}

type fingerprintCell struct {
	fingerprintKey
	fingerprintStatus
	Closest string   `json:"closest"`
	TopIDs  []string `json:"top_ids"`
	Reason  string   `json:"reason"`
}

func (c *fingerprintCell) setRanking(closest, runnerUp, reason string) {
	c.Closest, c.Reason = closest, reason
	c.TopIDs = c.TopIDs[:0]
	for _, id := range []string{closest, runnerUp} {
		if id != "" {
			c.TopIDs = append(c.TopIDs, id)
		}
	}
}

type fingerprintList struct {
	Configured  bool              `json:"configured"`
	Error       string            `json:"error,omitempty"`
	BankBuiltAt *string           `json:"bank_built_at"`
	Cells       []fingerprintCell `json:"cells"`
}

type fingerprintDetail struct {
	fingerprintCell
	ChannelName string `json:"channel_name"`
	ReferenceID string `json:"reference_id"`
	BankBuiltAt string `json:"bank_built_at"`
	fingerprintEvidence
	ReturnedModel string              `json:"returned_model"`
	History       []fingerprintStatus `json:"history"`
}

func (b *fingerprintBank) cell(r model.FingerprintRoute) fingerprintCell {
	c := fingerprintCell{fingerprintKey: fingerprintKey{r.ChannelId, r.Lane, r.ModelName}, TopIDs: make([]string, 0, 2)}
	if _, ok := b.fingerprintReferenceID(r.ModelName); !ok {
		c.fingerprintStatus = fingerprintStatus{State: "uncovered"}
	} else if r.CheckedAt == nil {
		c.State = "pending"
	} else {
		c.fingerprintStatus = fingerprintStatus{r.State, r.CheckedAt}
		c.setRanking(r.ClosestID, r.RunnerUpID, r.Reason)
	}
	return c
}

func GetFingerprints(c *gin.Context) {
	b, err := configuredFingerprintBank()
	out := fingerprintList{Cells: []fingerprintCell{}}
	if err != nil {
		out.Error = err.Error()
	}
	if b != nil {
		out.Configured = true
		out.BankBuiltAt = &b.built
		routes, err := model.LoadFingerprintRoutes(nil)
		if err != nil {
			httperr.Write(c, err)
			return
		}
		for _, r := range routes {
			out.Cells = append(out.Cells, b.cell(r))
		}
	}
	common.ApiSuccess(c, out)
}

func GetFingerprintDetail(c *gin.Context) {
	var key fingerprintKey
	if c.ShouldBindQuery(&key) != nil {
		httperr.Invalid(c, "route")
		return
	}
	fingerprintResponse(c, key, false)
}

func RunFingerprint(c *gin.Context) {
	var key fingerprintKey
	if c.ShouldBindJSON(&key) != nil {
		httperr.Invalid(c, "body")
		return
	}
	fingerprintResponse(c, key, true)
}

func fingerprintResponse(c *gin.Context, key fingerprintKey, run bool) {
	b, _ := configuredFingerprintBank()
	if b == nil {
		httperr.Invalid(c, "fingerprint_bank_dir")
		return
	}
	cell := model.RouteObservationCell{ChannelId: key.ChannelID, Lane: key.Lane, ModelName: key.Model}
	routes, err := model.LoadFingerprintRoutes(&cell)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	if len(routes) == 0 {
		httperr.Invalid(c, "route")
		return
	}
	r := routes[0]
	ref, covered := b.fingerprintReferenceID(key.Model)
	if run {
		if !covered {
			httperr.Invalid(c, "model")
			return
		}
		check, e := runFingerprintCheck(c.Request.Context(), b, cell, time.Time{})
		switch {
		case errors.Is(e, errFingerprintBusy):
			httperr.Code(c, types.ErrorCodeChannelTaskRunning, types.D{"task": "fingerprint"})
			return
		case errors.Is(e, errFingerprintUnavailable):
			httperr.Invalid(c, "route")
			return
		case errors.Is(e, errFingerprintBudget) && check.ID == 0:
			httperr.Invalid(c, "probe_budget", types.D{"reason": e.Error()})
			return
		case e != nil && !errors.Is(e, errFingerprintBudget):
			httperr.Write(c, e)
			return
		}
	}
	out := fingerprintDetail{fingerprintCell: b.cell(r), ChannelName: r.ChannelName, ReferenceID: ref, BankBuiltAt: b.built, History: []fingerprintStatus{}}
	if covered {
		rows, err := model.FingerprintHistory(cell)
		if err != nil {
			httperr.Write(c, err)
			return
		}
		for i := len(rows) - 1; i >= 0; i-- {
			out.History = append(out.History, fingerprintStatus{rows[i].State, &rows[i].CheckedAt})
		}
		if len(rows) > 0 {
			last := rows[0]
			out.fingerprintStatus = out.History[len(out.History)-1]
			out.setRanking(last.ClosestID, last.RunnerUpID, last.Reason)
			out.ReferenceID, out.BankBuiltAt, out.ReturnedModel = last.ReferenceID, last.BankBuiltAt, last.ReturnedModel
			if last.Detail != "" {
				if err := json.Unmarshal([]byte(last.Detail), &out.fingerprintEvidence); err != nil {
					httperr.Write(c, err)
					return
				}
			}
		}
	}
	if out.Ranking == nil {
		out.Ranking = []fingerprintRank{}
	}
	if out.Answers == nil {
		out.Answers = []fingerprintAnswer{}
	}
	common.ApiSuccess(c, out)
}
