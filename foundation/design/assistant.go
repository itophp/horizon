package design

import . "goa.design/goa/v3/dsl"

// The embedded workspace agent selects capability and browser WebMCP tools.
// Browser tools execute in the originating page; the authenticated server owns
// model execution and checkpoints. Model settings are never browser input.

var AssistantMessage = Type("AssistantMessage", func() {
	Description("One turn of the assistant conversation. Tool output is attributed to its call id.")
	Attribute("role", String, func() { Enum("system", "user", "assistant", "tool") })
	Attribute("content", String, func() { MaxLength(8000) })
	Attribute("toolCallId", String, func() { MaxLength(120) })
	Attribute("toolCalls", ArrayOf(AssistantToolCall), func() { MaxLength(10) })
	Required("role", "content")
})

var AssistantTool = Type("AssistantTool", func() {
	Description("Page tool definition supplied by the browser. The model may request it; the page executes it.")
	Attribute("name", String, func() { MinLength(1); MaxLength(64) })
	Attribute("description", String, func() { MaxLength(2000) })
	Attribute("parameters", Any)
	Required("name", "description", "parameters")
})

var AssistantToolCall = Type("AssistantToolCall", func() {
	Attribute("id", String)
	Attribute("name", String)
	Attribute("arguments", String)
	Required("id", "name", "arguments")
})

var AssistantReply = Type("AssistantReply", func() {
	Attribute("content", String)
	Attribute("toolCalls", ArrayOf(AssistantToolCall))
	Attribute("model", String)
	Required("content", "toolCalls", "model")
})

var AssistantStatus = Type("AssistantStatus", func() {
	Description("Availability projection for the launcher. Credentials and endpoints are never returned.")
	Attribute("enabled", Boolean)
	Attribute("configured", Boolean)
	Attribute("agentEnabled", Boolean)
	Attribute("model", String)
	Required("enabled", "configured", "agentEnabled", "model")
})

var AssistantAgentReply = Type("AssistantAgentReply", func() {
	Description("Eino agent answer. Tool names are labels only; arguments and payloads stay server side.")
	Attribute("content", String)
	Attribute("tools", ArrayOf(String))
	Attribute("approvalIds", ArrayOf(Int64), "Pending capability confirmations belonging to this response.")
	Attribute("model", String)
	Attribute("mode", String, func() { Enum("agent", "workflow") })
	Attribute("runId", Int64)
	Attribute("resumeToken", String)
	Attribute("pageCall", AssistantToolCall, "One WebMCP call to execute in the originating browser before resuming this task.")
	Required("content", "tools", "model", "mode")
})

var KnowledgeDocument = Type("KnowledgeDocument", func() {
	Attribute("id", Int64)
	Attribute("title", String)
	Attribute("source", String)
	Attribute("chunks", Int64)
	Attribute("createdAt", String)
	Required("id", "title", "source", "chunks", "createdAt")
})

var KnowledgeIngested = Type("KnowledgeIngested", func() {
	Attribute("id", Int64)
	Required("id")
})

var _ = Service("assistant", func() {
	Description("Embedded assistant gateway. Resolves the deployment model configuration on the server; the browser never receives the credential.")
	Security(SessionCookie)
	Error("unauthenticated", IAMProblem)
	Error("forbidden", IAMProblem)
	Error("invalid", IAMProblem)
	Error("unavailable", IAMProblem)
	Error("internal", IAMProblem)
	HTTP(func() {
		Header("cookie:Cookie")
		Response("unauthenticated", StatusUnauthorized)
		Response("forbidden", StatusForbidden)
		Response("invalid", StatusBadRequest)
		Response("unavailable", StatusServiceUnavailable)
		Response("internal", StatusInternalServerError)
	})
	Method("status", func() {
		Description("Report whether the assistant is enabled for this workspace and which model is configured.")
		Payload(func() { cookiePayload() })
		Result(AssistantStatus)
		HTTP(func() { GET("/api/assistant/status"); Response(StatusOK) })
	})
	Method("chat", func() {
		Description("Send the conversation and the currently registered page tools; returns assistant text plus any requested tool calls.")
		Payload(func() {
			cookiePayload()
			Attribute("messages", ArrayOf(AssistantMessage), func() { MinLength(1); MaxLength(60) })
			Attribute("tools", ArrayOf(AssistantTool), func() { MaxLength(40) })
			Required("messages")
		})
		Result(AssistantReply)
		Error("ai_agent_unbound", IAMProblem)
		HTTP(func() {
			POST("/api/assistant/chat")
			Response(StatusOK)
			Response("ai_agent_unbound", StatusUnprocessableEntity)
		})
	})
	Method("agent", func() {
		Description("Run the Eino agent for one question. The agent decides whether to search the knowledge base.")
		Payload(func() {
			cookiePayload()
			Attribute("question", String, func() { MinLength(1); MaxLength(2000) })
			Attribute("sessionId", String, func() { MaxLength(80) })
			Attribute("page", AIPage)
			Attribute("tools", ArrayOf(AssistantTool), func() { MaxLength(40) })
			Attribute("runId", Int64, func() { Minimum(1) })
			Attribute("resumeToken", String, func() { MaxLength(80) })
			Attribute("toolCallId", String, func() { MaxLength(120) })
			Attribute("toolResult", String, func() { MaxLength(12000) })
			Required("question")
		})
		Result(AssistantAgentReply)
		Error("ai_agent_unbound", IAMProblem)
		HTTP(func() {
			POST("/api/assistant/agent")
			Response(StatusOK)
			Response("ai_agent_unbound", StatusUnprocessableEntity)
		})
	})
	Method("workflow", func() {
		Description("Run the retrieval workflow: retrieve, ground the prompt, then answer. Always grounded.")
		Payload(func() {
			cookiePayload()
			Attribute("question", String, func() { MinLength(1); MaxLength(2000) })
			Required("question")
		})
		Result(AssistantAgentReply)
		Error("ai_agent_unbound", IAMProblem)
		HTTP(func() {
			POST("/api/assistant/workflow")
			Response(StatusOK)
			Response("ai_agent_unbound", StatusUnprocessableEntity)
		})
	})
	Method("knowledge", func() {
		Description("List indexed knowledge documents for the current tenant.")
		Payload(func() { cookiePayload() })
		Result(ArrayOf(KnowledgeDocument))
		HTTP(func() { GET("/api/assistant/knowledge"); Response(StatusOK) })
	})
	Method("ingest", func() {
		Description("Index one tenant document via knowledge.create. Supply Idempotency-Key to replay a submission.")
		Error("conflict", IAMProblem)
		Error("ai_embedding_incomplete", IAMProblem)
		Payload(func() {
			cookiePayload()
			Attribute("title", String, func() { MinLength(1); MaxLength(200) })
			Attribute("content", String, func() { MinLength(1); MaxLength(40000) })
			Attribute("idempotencyKey", String, func() { MinLength(1); MaxLength(120) })
			Required("title", "content")
		})
		Result(KnowledgeIngested)
		HTTP(func() {
			POST("/api/assistant/knowledge")
			Header("idempotencyKey:Idempotency-Key")
			Response(StatusCreated)
			Response("conflict", StatusConflict)
			Response("ai_embedding_incomplete", StatusServiceUnavailable)
		})
	})
})
