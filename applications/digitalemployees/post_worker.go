package digitalemployees

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

// Only the in-process worker may carry a model result across the Gateway.
// Public invocation inputs and outbox payloads never contain the generated text.
type stepKey struct{}
type stepResult struct {
	step            AgentStep
	answer, failure string
}

func dispatchRun(ctx context.Context, gw *gateway.Gateway, tenant string, id int64, action string, patch stepResult) error {
	ctx = context.WithValue(ctx, stepKey{}, patch)
	return dispatchPage(ctx, []int64{id}, gw.Invoke, advance, "digital-employee-run:", func(id int64) (string, contracts.Input) {
		return tenant, contracts.Input{"id": id, "action": action}
	})
}

func (m *Module) runPosts(ctx context.Context, gw *gateway.Gateway) {
	q := db.New(m.Pool)
	var wg sync.WaitGroup
	wg.Go(func() {
		pollQueue(ctx, advance, func() error {
			due, err := q.ListRunSchedules(ctx)
			if err != nil {
				return err
			}
			var failures []error
			for _, r := range due {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err := dispatchRun(ctx, gw, r.TenantID, r.ID, "schedule", stepResult{}); err != nil {
					failures = append(failures, err)
				}
			}
			return errors.Join(failures...)
		})
	})
	pollQueue(ctx, advance, func() error {
		tasks, err := q.ListRunWork(ctx)
		if err != nil {
			return err
		}
		var failures []error
		for _, t := range tasks {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if t.State == "running" {
				err = dispatchRun(ctx, gw, t.TenantID, t.ID, "expire", stepResult{})
			} else {
				err = m.executeRun(ctx, gw, q, t.TenantID, t.ID)
			}
			if err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	})
	wg.Wait()
}

func (m *Module) delegated(ctx context.Context, q *db.Queries, core *dbgen.Queries, row db.DigitalEmployeeRun) (context.Context, error) {
	active, err := q.ActiveRun(ctx, db.ActiveRunParams{TenantID: row.TenantID, ID: row.ID})
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, contracts.Problem("conflict")
	}
	ai := m.ai.Load()
	if ai == nil || ai.Core == nil {
		return nil, contracts.Problem("unavailable")
	}
	principal, err := ai.Core.Identity.WithReadQueries(core).PrincipalForBoundTask(ctx, row.TenantID, row.ActorID, row.BindingID)
	if err != nil {
		return nil, err
	}
	if !principal.Can("assistant:use") || !principal.Can(prefix+"run.start") || row.TriggerKind != "test" && !principal.Can(prefix+"post.enable") {
		return nil, contracts.Problem("forbidden")
	}
	return identity.WithPrincipal(ctx, principal), nil
}

func (m *Module) executeRun(ctx context.Context, gw *gateway.Gateway, q *db.Queries, tenant string, id int64) error {
	send := func(action string, patch stepResult) error { return dispatchRun(ctx, gw, tenant, id, action, patch) }
	if err := send("claim", stepResult{}); err != nil {
		return err
	}
	row, err := q.RunByID(ctx, db.RunByIDParams{TenantID: tenant, ID: id})
	if err != nil {
		return err
	}
	var c PostConfig
	var agents []AgentRef
	var answer string
	if err = json.Unmarshal(row.Config, &c); err == nil {
		err = json.Unmarshal(row.Agents, &agents)
	}
	if err == nil {
		ai := m.ai.Load()
		runRef := "digitalEmployee:" + strconv.FormatInt(row.ID, 10)
		answer, err = executeAgents(ctx, ai, gw, runRef, c, agents, observation(row), func(ctx context.Context) (context.Context, error) {
			return m.delegated(ctx, q, dbgen.New(m.Pool), row)
		}, func(step AgentStep) error { return send("step", stepResult{step: step}) })
	}
	if err != nil {
		return send("finish", stepResult{failure: governance.Code(err)})
	}
	return send("finish", stepResult{answer: answer})
}

// Keep the original synthetic evidence separate from the deterministic
// 1.0 trial decisions. Only the evidence is passed to the model.
var sampleEvidence = map[string]string{
	"H01": "招聘邮箱新信。正文：应聘数控编程，附件为本人简历。唯一附件可读、信息完整，查重无匹配。",
	"H02": "招聘专员转交两位候选人的简历。甲的文件可读且查重无匹配，乙的 PDF 加密打不开。",
	"H03": "招聘邮箱收到求职材料。附件可读，查重显示同一联系方式有多条旧档，无法确认是否同一人。",
	"H04": "招聘投递消息 m-08 的附件 f-02 已关联简历 R-83。同步时又收到同一个来源事件和同一个附件。",
	"H05": "共用邮箱来信。客户请查看本公司工程师履历作为供应商审查附件，未提出应聘，请销售答复是否收到。",
	"H06": "共用邮箱来信。正文仅有‘附件请查收’，附件名 scan.pdf，尚未取得内容，也无相关往来。",
	"H07": "共用邮箱收到系统例行周报，已确认只供阅览，发件人声明无须回复或办理。",
	"F01": "SO-217 周一 09:00，跟单员已接单。本次目标 60，当前可发 40，另有 30 件待检，其余未完工，14 点复查。",
	"F02": "SO-217 到了周一 14:00，未收到新报工。复查实时库存，当前可发 55，本次目标仍为 60。",
	"F03": "SO-217 本轮只核查是否可发 60 件。当前可发 65 件，已核实无其他占用、物流可行且已向授权负责人反馈。尚未实际发货。",
	"F04": "SO-219 本次需发 80。机床显示 110 个循环，检验放行数据缺失，库存快照已过期，无法确定可发数量。",
	"F05": "SO-217 客户修订需求，当前经确认的首批目标从 60 调整为 80。最新可发 65，无已发数量。上一轮已满足原 60 件的核查条件。",
	"F06": "SO-217 整单目标 100，实际已经发出 60，余量仍需跟进。本次剩余需发 40，最新可发 8，不含已发数量。",
	"F07": "SO-221 本次需求为 12 套，仓库在库数为 500 个零件，缺少配套关系，无法核准套数。",
	"C01": "客户咨询能否提前到周三分批先发 60 件，尚未提供当前可发库存。",
}

func observation(row db.DigitalEmployeeRun) string {
	return row.Reason + "\n" + sampleEvidence[row.Sample]
}

// Lifecycle writes and schedule changes use the same post lock as a human
// edit, pause or incoming observation. Never hold a transaction during inference.
func (m *Module) advanceRun(ctx context.Context, tx pgx.Tx, tenant string, c postCommand) error {
	patch, ok := ctx.Value(stepKey{}).(stepResult)
	if !ok {
		return contracts.Problem("forbidden")
	}
	q := db.New(tx)
	key := db.RunByIDParams{TenantID: tenant, ID: c.ID}
	first, err := q.RunByID(ctx, key)
	if err != nil {
		return err
	}
	post, err := q.LockPost(ctx, db.LockPostParams{TenantID: tenant, ID: first.PostID})
	if err != nil {
		return err
	}
	row, err := q.RunByID(ctx, key)
	if err != nil {
		return err
	}
	conflict := contracts.Problem("conflict")
	if c.Action == "schedule" {
		if !post.Enabled || post.Revision != row.Revision || row.TriggerKind != "event" {
			return conflict
		}
		return schedule(ctx, q, row)
	}
	if c.Action == "claim" {
		if row.State != "queued" {
			return conflict
		}
		return q.ClaimRun(ctx, db.ClaimRunParams{TenantID: tenant, ID: c.ID})
	}
	if row.State != "running" {
		return conflict
	}
	finish := func(state, failure string) error {
		return q.EndRun(ctx, db.EndRunParams{TenantID: tenant, ID: c.ID, State: state, Failure: failure})
	}
	switch c.Action {
	case "expire":
		if time.Since(row.UpdatedAt.Time) < 5*time.Minute {
			return conflict
		}
		return finish("failed", "timeout")
	case "step":
		data, err := json.Marshal(patch.step)
		if err != nil {
			return err
		}
		return q.RecordStep(ctx, db.RecordStepParams{TenantID: tenant, ID: c.ID, Step: data})
	case "finish":
		if _, err = m.delegated(ctx, q, dbgen.New(tx), row); err != nil {
			return finish("cancelled", governance.Code(err))
		}
		if patch.failure != "" {
			return finish("failed", patch.failure)
		}
		if !validAgentText(patch.answer) {
			return finish("failed", "unavailable")
		}
		if err = q.CreateDraft(ctx, db.CreateDraftParams{TenantID: tenant, RunID: c.ID, Content: patch.answer}); err != nil {
			return err
		}
		return finish("succeeded", "")
	}
	return conflict
}

func schedule(ctx context.Context, q *db.Queries, row db.DigitalEmployeeRun) error {
	var conf PostConfig
	if err := json.Unmarshal(row.Config, &conf); err != nil {
		return err
	}
	now := time.Now()
	isDue := func(at pgtype.Timestamptz) bool { return at.Valid && !at.Time.After(now) }
	if !isDue(row.NextScanAt) && !isDue(row.ReviewAt) {
		return contracts.Problem("conflict")
	}
	job := db.CreateRunParams{TenantID: row.TenantID, PostID: row.PostID, Revision: row.Revision, Config: row.Config, Agents: row.Agents, ActorID: row.ActorID, BindingID: row.BindingID, Sample: row.Sample, EventKey: row.EventKey, ObjectRef: row.ObjectRef, ObservedAt: row.ObservedAt, State: "queued"}
	evidence := row.ObjectRef + " · " + row.Sample + " · " + timestamp(row.ObservedAt)
	if isDue(row.ReviewAt) {
		job.TriggerKind, job.Reason = "review", "到期复查，尚无更新的观察 · "+evidence
		if _, err := q.CreateRun(ctx, job); err != nil {
			return err
		}
		row.ReviewAt = pgtype.Timestamptz{}
	}
	if isDue(row.NextScanAt) {
		scanned, err := q.Scanned(ctx, db.ScannedParams{TenantID: row.TenantID, PostID: row.PostID, EventKey: row.EventKey})
		if err != nil {
			return err
		}
		job.TriggerKind, job.Reason = "interval", "定期巡检 · "+evidence
		if scanned {
			job.State = "unchanged"
			job.Reason += " · 快照未变化，已处理或正在处理"
		}
		if _, err = q.CreateRun(ctx, job); err != nil {
			return err
		}
		row.NextScanAt = dueAfter(now, conf.IntervalMinutes)
	}
	return q.SetSchedule(ctx, db.SetScheduleParams{TenantID: row.TenantID, ID: row.ID, NextScanAt: row.NextScanAt, ReviewAt: row.ReviewAt})
}
