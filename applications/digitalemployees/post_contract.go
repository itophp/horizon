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
	Name            string   `json:"name"`
	Role            string   `json:"role"`
	Goal            string   `json:"goal"`
	Scope           string   `json:"scope"`
	Criteria        string   `json:"criteria"`
	Limits          string   `json:"limits"`
	Source          string   `json:"source"`
	Mode            string   `json:"mode"`
	Agents          []string `json:"agents"`
	Triggers        []string `json:"triggers"`
	IntervalMinutes int64    `json:"intervalMinutes,omitempty"`
	ReviewMinutes   int64    `json:"reviewMinutes,omitempty"`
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
	source := contracts.Enum("mail", "order")
	desc := contracts.Str(1, 500)
	cfg := fields{"id": idField(), "revision": idField(), "name": contracts.Str(1, 100), "role": contracts.Str(1, 100), "scope": desc, "goal": desc, "criteria": desc, "limits": desc, "source": source, "mode": mode, "agents": contracts.Array(contracts.Str(1, 256), 1, 256), "triggers": contracts.Array(contracts.Enum("manual", "event", "interval", "review"), 1, 4), "intervalMinutes": contracts.Int(1, 153722867), "reviewMinutes": contracts.Int(1, 153722867)}
	required := []string{"name", "role", "scope", "goal", "criteria", "limits", "source", "mode", "agents", "triggers"}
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
	start := mutation("run.start", "Submit a synthetic observation or run a digital employee", runEntity, "run.submitted", contracts.Object(fields{
		"id": idField(), "revision": idField(), "trigger": contracts.Enum("test", "manual", "event"), "eventKey": contracts.Str(1, 120), "objectRef": contracts.Str(1, 120), "observedAt": contracts.Str(1, 40),
		"sample": contracts.Enum("H01", "H02", "H03", "H04", "H05", "H06", "H07", "C01", "F01", "F02", "F03", "F04", "F05", "F06", "F07")}, "id", "revision", "trigger", "sample"), postEntity)
	start.SuccessEvents = append(start.SuccessEvents, prefix+"run.duplicate")
	worker := mutation("run.advance", "Advance the execution of a delegated digital employee", runEntity, "run.advanced", contracts.Object(fields{"id": idField(), "action": contracts.Enum("schedule", "claim", "step", "finish", "expire")}, "id", "action"), postEntity, draftEntity)
	worker.Permission = ""
	worker.Tags = []string{"digitalEmployees", "system-only", "internal"}
	worker.AllowedOrigins = []contracts.Origin{contracts.OriginEvent}
	ask := definition("aiva.ask", "Ask the published Aiva for a draft or diagnosis", postEntity, contracts.Object(fields{"question": contracts.Str(1, 2000), "postId": idField(), "runId": idField(), "agentRef": contracts.Str(1, 256), "context": contracts.Str(0, 3000)}, "question"), contracts.Object(fields{"agent": agent, "answer": text(), "suggestion": aivaSuggestionSchema()}, "agent", "answer"))
	ask.TransientResult = true
	ask.Entities = []string{postEntity, runEntity}
	getRun := definition("run.get", "Inspect a digital employee execution", runEntity, id, contracts.Object(detail, append(runRequired, "mode", "planned", "reason", "goal", "steps")...))
	getRun.Entities = []string{runEntity, draftEntity}
	return []contracts.Definition{
		definition("agent.list", "Discover available published digital employee agents", postEntity, contracts.Object(fields{"keyword": keyword}), contracts.Object(fields{"items": contracts.Array(agent, 0, 256), "aiva": agent}, "items")), ask,
		posts, definition("post.get", "Read a digital employee configuration", postEntity, id, contracts.Object(full, append(required, "id", "revision", "enabled", "resolved")...)),
		mutation("post.save", "Save a paused digital employee", postEntity, "post.saved", contracts.Object(cfg, required...), runEntity),
		mutation("post.enable", "Enable and delegate a digital employee", postEntity, "post.enabled", edit),
		mutation("post.pause", "Pause a digital employee", postEntity, "post.paused", edit, runEntity),
		start, worker, runs, getRun,
		definition("draft.get", "Open the isolated output of a digital employee", draftEntity, id, contracts.Object(fields{"id": idField(), "content": text(), "review": review, "note": text(), "createdAt": text()}, "id", "content", "review", "createdAt")),
		mutation("draft.review", "Review an isolated digital employee draft", draftEntity, "draft.reviewed", contracts.Object(fields{"id": idField(), "review": contracts.Enum("approved", "returned"), "note": contracts.Str(0, 500)}, "id", "review")),
	}
}
