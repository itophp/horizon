package routing

import (
	"context"
	"fmt"

	c "horizon/foundation/kernel/capability/contracts"
)

const ApplicantChoice = "applicant_choice"

type ApproverChoice struct {
	NodeID     string  `json:"nodeId"`
	AccountIDs []int64 `json:"accountIds"`
}

// ChoiceID identifies only an editable step in the current evaluation.
func (step EvaluatedNode) ChoiceID() string {
	if step.Selector == ApplicantChoice {
		return step.NodeID
	}
	return step.optionalChoiceID
}

// Resolve reporting relationships before accepting choices. A restored manager
// or a changed branch invalidates the corresponding manual selection.
func applyChoices(nodes []EvaluatedNode, choices []ApproverChoice, mode evaluationMode) error {
	byID := make(map[string]*EvaluatedNode)
	for i := range nodes {
		if id := nodes[i].ChoiceID(); id != "" {
			if byID[id] != nil {
				return c.Invalid("approvalChoiceMismatch", "nodes", "")
			}
			byID[id] = &nodes[i]
		}
	}
	for i, choice := range choices {
		node, ok := byID[choice.NodeID]
		// Edits can stop a previously selected node from matching. Ignore
		// its old choices only during live display, never during a write.
		if !ok && mode == liveForm {
			continue
		}
		if !ok || len(node.AccountIDs) != 0 {
			return c.Invalid("approvalChoiceMismatch", fmt.Sprintf("approverChoices[%d].nodeId", i), "")
		}
		if len(choice.AccountIDs) == 0 {
			return c.Invalid("approvalChoiceRequired", fmt.Sprintf("approverChoices[%d].accountIds", i), "")
		}
		if node.Mode == "single" && len(choice.AccountIDs) != 1 {
			return c.Invalid("participantCount", fmt.Sprintf("approverChoices[%d].accountIds", i), node.Mode)
		}
		node.AccountIDs = choice.AccountIDs
	}
	if mode == finalRoute {
		for i, node := range nodes {
			if node.Selector == ApplicantChoice && len(node.AccountIDs) == 0 {
				return c.Invalid("approvalChoiceRequired", fmt.Sprintf("nodes[%d]", i), "")
			}
		}
	}
	return nil
}

// A draft may lack some approvers. Check the eligibility of the selected
// people and appended copies without requiring a complete route.
func ValidateDraftChoices(ctx context.Context, d Directory, f Facts, branches []Branch) error {
	_, err := evaluate(ctx, d, f, branches, draftSelection)
	return err
}

func checkApprovers(ids []int64, active map[int64]bool, applicant int64, field string) error {
	for _, id := range ids {
		if !active[id] {
			return c.Invalid("inactiveParticipant", field, "")
		}
		if applicant == id {
			return c.Invalid("selfApproval", field, "")
		}
	}
	return nil
}
