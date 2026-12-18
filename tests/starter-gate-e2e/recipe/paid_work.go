package recipe

const PaidWorkS4Reason = "S4 (4a9a84defd87) is absent from the tested yoke revision"

var PaidWorkLegs = [...]string{"freelancer", "directory", "solo"}
var PaidWorkSteps = [...]string{
	"create", "post", "bid_outside_range", "screen_and_award", "deliver", "submit_assignee",
	"claim_before_approval", "approve", "payout_without_approval", "pay",
	"replayed_payout", "ledger", "private_amounts",
}

// The directory award reaches the budget range check without sending a provider award.
func PaidWorkStepApplies(leg, step string) bool {
	return step != "bid_outside_range" || leg == "directory"
}

func PaidWorkCases() []string {
	var cases []string
	for _, leg := range PaidWorkLegs {
		for _, step := range PaidWorkSteps {
			if PaidWorkStepApplies(leg, step) {
				cases = append(cases, leg+"/"+step)
			}
		}
	}
	return cases
}
