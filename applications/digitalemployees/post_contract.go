package digitalemployees

import (
	"maps"

	"horizon/foundation/kernel/capability/contracts"
)

const (
	postEntity  = "digital_employee_post"
	runEntity   = "digital_employee_run"
	draftEntity = "digital_employee_draft"
	advance     = prefix + "run.advance"
)

type PostConfig struct {
	SourceEntity    string                    `json:"sourceEntity,omitempty"`
	Allow           []string                  `json:"allow"`
	Deny            []string                  `json:"deny"`
	Events          []string                  `json:"events"`
	Parameters      map[string]any            `json:"parameters,omitempty"`
	Constraints     map[string]map[string]any `json:"constraints,omitempty"`
	Name            string                    `json:"name"`
	Role            string                    `json:"role"`
	Goal            string                    `json:"goal"`
	Scope           string                    `json:"scope"`
	Criteria        string                    `json:"criteria"`
	Limits          string                    `json:"limits"`
	Source          string                    `json:"source"`
	Mode            string                    `json:"mode"`
	Agents          []string                  `json:"agents"`
	Triggers        []string                  `json:"triggers"`
	IntervalMinutes int64                     `json:"intervalMinutes,omitempty"`
	ReviewMinutes   int64                     `json:"reviewMinutes,omitempty"`
}

func postDefinitions() []contracts.Definition {
	type fields = map[string]*contracts.Schema
	text := contracts.Text
	id := contracts.Object(fields{"id": idField()}, "id")
	edit := contracts.Object(fields{"id": idField(), "revision": idField()}, "id", "revision")
	agent := contracts.Object(fields{"ref": text(), "name": text()}, "ref", "name")
	agents := contracts.Array(agent, 0, 256)
	keyword := contracts.Str(0, 200)
	mode := contracts.Enum("main", "multi")
	triggers := contracts.Array(contracts.Enum("manual", "event", "interval", "review"), 1, 4)
	source := contracts.Str(1, 256)
	desc := contracts.Str(1, 500)
	cfg := fields{"id": idField(), "revision": idField(), "name": contracts.Str(1, 100), "role": contracts.Str(1, 100), "scope": desc, "goal": desc, "criteria": desc, "limits": desc, "source": source, "mode": mode, "agents": contracts.Array(contracts.Str(1, 256), 1, 256), "triggers": contracts.Array(contracts.Enum("manual", "event", "interval", "review"), 1, 4), "intervalMinutes": contracts.Int(1, 153722867), "reviewMinutes": contracts.Int(1, 153722867)}
	refs := contracts.Array(contracts.Str(1, 256), 0, 256)
	cfg["events"], cfg["allow"], cfg["deny"] = refs, refs, refs
	cfg["parameters"], cfg["constraints"] = contracts.FreeObject(), contracts.FreeObject()
	required := []string{"allow", "deny", "events", "name", "role", "scope", "goal", "criteria", "limits", "source", "mode", "agents", "triggers"}
	full := maps.Clone(cfg)
	full["enabled"] = contracts.Bool()
	full["resolved"] = agents
	post := contracts.Object(fields{"id": idField(), "revision": idField(), "name": text(), "role": text(), "enabled": contracts.Bool(), "agents": agents, "mode": mode, "triggers": triggers, "source": source}, "id", "revision", "name", "role", "enabled", "agents", "mode", "triggers", "source")
	elapsed := contracts.Int(0, 1<<53)
	step := contracts.Object(fields{"ref": text(), "name": text(), "stage": text(), "input": text(), "output": text(), "error": text(), "startedAt": text(), "elapsedMs": elapsed}, "ref", "name", "stage", "input", "output", "error", "startedAt", "elapsedMs")
	run := fields{"id": idField(), "postId": idField(), "revision": idField(), "name": text(), "role": text(), "trigger": text(), "state": text(), "createdAt": text(), "elapsedMs": elapsed, "agents": agents, "hasDraft": contracts.Bool()}
	runRequired := []string{"id", "postId", "revision", "name", "role", "trigger", "state", "createdAt", "elapsedMs", "agents", "hasDraft"}
	review := contracts.Enum("pending", "approved", "returned")
	detail := maps.Clone(run)
	maps.Copy(detail, fields{"mode": mode, "planned": agents, "reason": text(), "goal": text(), "steps": contracts.Array(step, 0, 257), "error": text(), "review": review})
	posts := list("post.list", "List agent-backed digital employees", postEntity, post)
	posts.Input.Properties["keyword"] = keyword
	posts.Input.Properties["state"] = contracts.Enum("all", "enabled", "paused")
	runs := list("run.list", "List digital employee executions", runEntity, contracts.Object(run, runRequired...), draftEntity)
	runs.Input.Properties["keyword"] = keyword
	runs.Input.Properties["state"] = contracts.Enum("all", "queued", "running", "succeeded", "failed", "unchanged", "cancelled")
	start := mutation("run.start", "Run a digital employee against its authorized source", runEntity, "run.submitted", contracts.Object(fields{
		"id": idField(), "revision": idField(), "trigger": contracts.Enum("test", "manual")}, "id", "revision", "trigger"), postEntity)
	worker := mutation("run.advance", "Advance the execution of a delegated digital employee", runEntity, "run.advanced", contracts.Object(fields{"id": idField(), "action": contracts.Enum("event", "interval", "schedule", "unchanged", "claim", "step", "finish", "expire")}, "id", "action"), postEntity, draftEntity)
	worker.Permission = ""
	worker.Tags = []string{"digitalEmployees", "system-only", "internal"}
	worker.AllowedOrigins = []contracts.Origin{contracts.OriginEvent}
	getRun := definition("run.get", "Inspect a digital employee execution", runEntity, id, contracts.Object(detail, append(runRequired, "mode", "planned", "reason", "goal", "steps")...))
	getRun.Entities = []string{runEntity, draftEntity}
	getRun.TransientResult = true
	catalog := definition("agent.list", "List eligible published agents for a digital employee 数字员工可选智能体", postEntity, contracts.Object(fields{"keyword": keyword}), contracts.Object(fields{"items": contracts.Array(agent, 0, 256)}, "items"))
	option := contracts.Object(fields{"ref": text(), "title": text(), "readOnly": contracts.Bool(), "input": text(), "events": refs}, "ref", "title", "readOnly", "input", "events")
	sources := definition("source.list", "List authorized actions and event bindings for digital employees 数字员工感知来源和可订阅事件", postEntity,
		contracts.Object(fields{"agents": cfg["agents"]}, "agents"), contracts.Object(fields{"items": {Type: "array", Items: option}}, "items"))
	catalog.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
	sources.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
	createFields := maps.Clone(cfg)
	delete(createFields, "id")
	delete(createFields, "revision")
	createFields["enable"] = &contracts.Schema{Type: "boolean", Description: "True only if the user explicitly requested starting this employee now. Otherwise false."}
	create := mutation("post.create", "Create a digital employee 创建数字员工并按明确要求启用", postEntity, "post.saved", contracts.Object(createFields, append(required, "enable")...))
	create.Description = "创建数字员工并保存岗位。先调用 digitalEmployee.agent.list 和 digitalEmployee.source.list，用实际的 Agent、动作版本和事件。source 选允许的只读查询，parameters 固定查询条件，constraints 按动作引用限定参数，allow 只列必须动作，deny 优先。只有用户明确要求启用时 enable=true。等待审批时不能报告创建成功。"
	create.Output = contracts.Object(fields{"id": idField(), "revision": idField(), "enabled": contracts.Bool(), "name": text(), "source": source, "events": refs, "allow": refs, "deny": refs}, "id", "revision", "enabled", "name", "source", "events", "allow", "deny")
	create.SuccessEvents = append(create.SuccessEvents, prefix+"post.enabled")
	create.AllowedOrigins = []contracts.Origin{contracts.OriginAgent}
	create.Risk, create.Approval = contracts.RiskHigh, contracts.ApprovalConfirm
	create.Tags = append(create.Tags, contracts.TagWorkbenchWrite, contracts.TagAssistantWrite)
	remove := mutation("post.remove", "Remove a digital employee and its run history", postEntity, "post.removed", edit, runEntity, draftEntity)
	decision := contracts.Object(fields{"id": idField(), "review": contracts.Enum("approved", "returned"), "note": contracts.Str(0, 500)}, "id", "review")
	complete := mutation("task.complete", "Complete a digital employee draft review", draftEntity, "task.completed", decision)
	complete.AllowedOrigins = []contracts.Origin{contracts.OriginCapability}
	reviewAction := mutation("draft.review", "Review a digital employee draft", draftEntity, "draft.reviewed", decision, runEntity)
	reviewAction.Layer = contracts.LayerOrchestration

	getPost := definition("post.get", "Read a digital employee configuration", postEntity, id, contracts.Object(full, append(required, "id", "revision", "enabled", "resolved")...))
	getPost.TransientResult = true
	getDraft := definition("draft.get", "Open the isolated output of a digital employee", draftEntity, id, contracts.Object(fields{"id": idField(), "content": text(), "review": review, "note": text(), "createdAt": text()}, "id", "content", "review", "createdAt"))
	getDraft.TransientResult = true
	return []contracts.Definition{
		catalog, sources, create, remove,
		posts, getPost,
		mutation("post.save", "Save a paused digital employee", postEntity, "post.saved", contracts.Object(cfg, required...), runEntity),
		mutation("post.enable", "Enable and delegate a digital employee", postEntity, "post.enabled", edit),
		mutation("post.pause", "Pause a digital employee", postEntity, "post.paused", edit, runEntity),
		start, worker, runs, getRun,
		getDraft,
		reviewAction, complete,
	}
}
