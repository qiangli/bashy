package agentos

import "github.com/qiangli/yoke/pkg/atlas"

// inboundApprovalRisk translates declared atlas effects into the ask chain's
// risk vocabulary. Deploy is an atlas stage, so it needs an explicit action
// declaration before it can be recognized as a risk here.
func inboundApprovalRisk(effect string) string {
	switch effect {
	case atlas.EffDestroy:
		return "delete"
	case atlas.EffSpend:
		return "money"
	case atlas.EffCred:
		return "credentials"
	default:
		return ""
	}
}
