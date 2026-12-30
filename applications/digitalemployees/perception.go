package digitalemployees

import "errors"

// Finding is a read-only proposal. A nil gap means the quantities cannot
// be compared or the proposal concerns mail. Zero is a verified result.
type Finding struct {
	Action string
	Reason string
	Gap    *int64
}

// These facts are transcribed from the phase-one synthetic snapshots.
// Intent and attachment checks are inputs, not claims of model inference.
type mailFacts struct {
	intent      string
	attachments []attachmentFacts
}

type attachmentFacts struct {
	state     string
	duplicate string
	receipt   string
}

func (f attachmentFacts) ready() bool {
	return f.state == "complete" && f.duplicate == "none" && f.receipt == ""
}

var mailSamples = map[string]mailFacts{
	"C01": {intent: "expedite_delivery"},
	"H01": {intent: "application", attachments: []attachmentFacts{{state: "complete", duplicate: "none"}}},
	"H02": {intent: "application", attachments: []attachmentFacts{{state: "complete", duplicate: "none"}, {state: "encrypted"}}},
	"H03": {intent: "application", attachments: []attachmentFacts{{state: "readable", duplicate: "possible"}}},
	"H04": {intent: "application", attachments: []attachmentFacts{{receipt: "R-83"}}},
	"H05": {intent: "supplier_audit"},
	"H06": {intent: "unknown"},
	"H07": {intent: "information_only"},
}

type orderFacts struct {
	required      int64
	available     *int64
	evidence      string
	logisticsOK   bool
	feedbackGiven bool
}

var orderSamples = map[string]orderFacts{
	// F01 excludes 30 awaiting inspection. F06 is already net of shipments.
	"F01": {required: 60, available: new(int64(40)), evidence: "verified"},
	"F02": {required: 60, available: new(int64(55)), evidence: "verified"},
	"F03": {required: 60, available: new(int64(65)), evidence: "verified", logisticsOK: true, feedbackGiven: true},
	"F04": {required: 80, evidence: "stale"},
	"F05": {required: 80, available: new(int64(65)), evidence: "verified"},
	"F06": {required: 40, available: new(int64(8)), evidence: "verified"},
	"F07": {required: 12, available: new(int64(500)), evidence: "unit_mismatch"},
}

func assess(source, sample string) (Finding, error) {
	switch source {
	case "mail":
		if mail, ok := mailSamples[sample]; ok {
			return assessMail(mail)
		}
	case "order":
		if order, ok := orderSamples[sample]; ok {
			result, err := assessOrder(order.required, order.available, order.evidence)
			if err != nil {
				return Finding{}, err
			}
			if result.Action == "quantity_met" && order.logisticsOK && order.feedbackGiven {
				result.Action, result.Reason = "check_complete", "check_confirmed"
			}
			return result, nil
		}
	}
	return Finding{}, errors.New("sample does not belong to this source")
}

func assessMail(mail mailFacts) (Finding, error) {
	switch mail.intent {
	case "expedite_delivery":
		return Finding{Action: "handoff", Reason: "delivery_request"}, nil
	case "supplier_audit":
		return Finding{Action: "sales_draft", Reason: "supplier_review"}, nil
	case "information_only":
		return Finding{Action: "ignore", Reason: "read_only_notice"}, nil
	case "unknown":
		return Finding{Action: "review", Reason: "unclear_intent"}, nil
	case "application":
		switch len(mail.attachments) {
		case 1:
			file := mail.attachments[0]
			switch {
			case file.receipt != "":
				return Finding{Action: "reuse", Reason: "existing_receipt"}, nil
			case file.duplicate == "possible":
				return Finding{Action: "review", Reason: "possible_duplicate"}, nil
			case file.ready():
				return Finding{Action: "propose_intake", Reason: "fresh_application"}, nil
			}
		case 2:
			first, second := mail.attachments[0], mail.attachments[1]
			if first.ready() && second.state == "encrypted" {
				return Finding{Action: "split_review", Reason: "split_attachments"}, nil
			}
		}
	}
	return Finding{}, errors.New("unsupported synthetic mail evidence")
}

// required is the approved remaining target for this check. available is
// net of reservations and excludes all quantities still awaiting inspection.
func assessOrder(required int64, available *int64, evidence string) (Finding, error) {
	if required < 0 || (available != nil && *available < 0) {
		return Finding{}, errors.New("quantities must be nonnegative")
	}
	switch evidence {
	case "stale", "unit_mismatch", "unknown":
		return Finding{Action: "verify_data", Reason: evidence}, nil
	case "verified":
		if available == nil {
			return Finding{}, errors.New("verified quantity is missing")
		}
		gap := max(required-*available, 0)
		if gap == 0 {
			return Finding{Action: "quantity_met", Reason: "quantity_sufficient", Gap: &gap}, nil
		}
		return Finding{Action: "follow_up", Reason: "shortfall", Gap: &gap}, nil
	}
	return Finding{}, errors.New("unrecognized quantity evidence")
}
