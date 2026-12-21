/*
Purpose: Give a provider one opportunity to replace an inadmissible request.
Used by: The Sift tool loop before dispatch.
Responsibilities: Classify rejected requests and provide fixed schema guidance without replaying them.
Important: Reject unknown tools, reused IDs and unsafe input. Never repeat a review or an execution.
*/
package ai

import "errors"

var (
	invalidReads    = errors.New("Sift could not validate the requested reads. Check the selected resource or try a narrower question. No reads from this batch ran.")
	invalidProposal = errors.New("Sift could not validate the change plan. No change from this request was submitted. Check the target and requested outcome.")
	invalidExcerpt  = errors.New("Sift could not validate the excerpt request. No text from this request was shared.")
)

// Use only local instructions. No call ID, argument, rejected model text or
// partially accepted batch is included in a correction.
func (r *toolRegistry) rejection(calls []modelCall, cause error) (error, string) {
	if cause == agentLimit {
		return cause, "Request a smaller batch within remainingCalls. Prioritize the missing evidence or summarize the gaps."
	}
	issue, specific := cause.(planIssue)
	if cause != invalidCall && !specific {
		return cause, ""
	}
	reason := invalidReads
	seen := map[string]bool{}
	for _, c := range calls {
		if !proposalID.MatchString(c.ID) || r.seen[c.ID] || seen[c.ID] {
			return cause, ""
		}
		seen[c.ID] = true
		switch {
		case isProposal(c.Name) && r.canPropose():
			reason = invalidProposal
		case c.Name == excerptName && r.nativeOnly():
			if reason != invalidProposal {
				reason = invalidExcerpt
			}
		case r.sourceID(c.Name) == "":
			return cause, ""
		}
	}
	switch reason {
	case invalidProposal:
		hint := "The proposed plan was rejected before review. For a single scale send propose_scale alone with just ref and integer replicas. Use ref selected for the selection. For other requested changes use propose_change alone with goal, steps (strings), current (zero-based index), reason, action and ref. Otherwise ask for clarification."
		if specific {
			return issue, string(issue) + " " + hint
		}
		return reason, hint
	case invalidExcerpt:
		return reason, "Request one excerpt alone using the evidence ID, one-based item and inclusive first and last line numbers, or continue with metadata."
	default:
		return reason, "This was an invalid read batch. Discover the API version first if missing a resource token. Use only resource tokens for list. For inspect use ref and section alone, or a discovered resource token and name. Omit unused fields."
	}
}
