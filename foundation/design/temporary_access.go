package design

import . "goa.design/goa/v3/dsl"

// PermissionDefinition is one grantable permission point of the three-level
// permission tree: application → module → permission. A capability is its own
// permission point (code = capability name, module derived from the
// <domain>.<object>.<action> naming convention); the few kernel authorities that
// are not a single capability (approval, access management, account security,
// assistant entry) remain as meta permissions.
var PermissionDefinition = Type("PermissionDefinition", func() {
	Attribute("code", String, func() {
		Description("Capability name or kernel meta permission.")
	})
	Attribute("application", String, func() {
		Description("First level: stable application id, framework or business.")
	})
	Attribute("applicationLabelKey", String, func() {
		Description("i18n key of the application label.")
	})
	Attribute("module", String, func() {
		Description("Second level: functional module id inside the application.")
	})
	Attribute("action", String, func() {
		Description("Last name segment of the capability.")
	})
	Attribute("title", String, func() {
		Description("Capability title; empty for meta permissions.")
	})
	Attribute("description", String, func() {
		Description("Capability description; empty for meta permissions.")
	})
	Attribute("temporaryEligible", Boolean)
	Attribute("scopeConfigurable", Boolean)
	Required("code", "application", "applicationLabelKey", "module", "action", "title", "description", "temporaryEligible", "scopeConfigurable")
})
var TemporaryAccessRecord = Type("TemporaryAccessRecord", func() {
	Attribute("id", Int64)
	Attribute("applicantId", Int64)
	Attribute("applicantName", String)
	Attribute("requestedGrants", ArrayOf(Grant))
	Attribute("requestedMinutes", Int)
	Attribute("reason", String)
	Attribute("status", String)
	Attribute("approvedGrants", ArrayOf(Grant))
	Attribute("approvedMinutes", Int)
	Attribute("reviewerId", Int64)
	Attribute("reviewerName", String)
	Attribute("reviewNote", String)
	Attribute("createdAt", String)
	Attribute("reviewedAt", String)
	Attribute("expiresAt", String)
	Required("id", "applicantId", "applicantName", "requestedGrants", "requestedMinutes", "reason", "status", "approvedGrants", "approvedMinutes", "reviewerId", "reviewerName", "reviewNote", "createdAt", "reviewedAt", "expiresAt")
})
var TemporaryAccessWorkspace = Type("TemporaryAccessWorkspace", func() {
	Attribute("requests", ArrayOf(TemporaryAccessRecord))
	Attribute("catalog", ArrayOf(PermissionDefinition))
	Attribute("effectiveGrants", ArrayOf(Grant))
	Attribute("canReview", Boolean)
	Required("requests", "catalog", "effectiveGrants", "canReview")
})

func temporaryDuration() {
	Attribute("minutes", Int, func() { Enum(30, 60, 120, 240, 480, 1440, 4320, 10080) })
	Required("minutes")
}
func temporaryMethods() {
	for _, op := range []string{"temporary_access", "request_temporary_access", "review_temporary_access", "cancel_temporary_access", "revoke_temporary_access"} {
		Method(op, func() {
			for _, code := range []string{"unauthenticated", "forbidden", "invalid", "not_found", "conflict"} {
				Error(code, IAMProblem)
			}
			Payload(func() {
				cookiePayload()
				if op == "request_temporary_access" || op == "review_temporary_access" {
					Attribute("grants", ArrayOf(Grant), func() { MaxLength(30) })
					Required("grants")
					temporaryDuration()
				}
				if op == "request_temporary_access" {
					Attribute("reason", String, func() { MinLength(5); MaxLength(500) })
					Required("reason")
				}
				if op == "review_temporary_access" {
					Attribute("decision", String, func() { Enum("approve", "reject") })
					Attribute("note", String, func() { MaxLength(500) })
					Required("decision", "note")
				}
				if op == "review_temporary_access" || op == "cancel_temporary_access" || op == "revoke_temporary_access" {
					Attribute("id", Int64, func() { Minimum(1) })
					Required("id")
				}
			})
			if op == "temporary_access" {
				Result(TemporaryAccessWorkspace)
			} else {
				Result(TemporaryAccessRecord)
			}
			HTTP(func() {
				Header("cookie:Cookie")
				switch op {
				case "temporary_access":
					GET("/api/admin/temporary-access")
				case "request_temporary_access":
					POST("/api/admin/temporary-access")
				case "review_temporary_access":
					POST("/api/admin/temporary-access/{id}/review")
				case "cancel_temporary_access":
					POST("/api/admin/temporary-access/{id}/cancel")
				case "revoke_temporary_access":
					POST("/api/admin/temporary-access/{id}/revoke")
				}
				Response(StatusOK)
				Response("unauthenticated", StatusUnauthorized)
				Response("forbidden", StatusForbidden)
				Response("invalid", StatusBadRequest)
				Response("not_found", StatusNotFound)
				Response("conflict", StatusConflict)
			})
		})
	}
}
