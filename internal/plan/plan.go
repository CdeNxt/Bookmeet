// Package plan holds BookMeet's plans as data: what each one allows. Which plan an account
// is on is decided centrally (internal/orgs/plans.go); what that plan lets it do is here,
// and nowhere else.
//
// The owner's decisions of 2026-12-08 (15:19, 15:44): Free has one calendar connection and
// up to 10 active personal links; Pro has no limit on either. Branding is step 2 of
// SPEC-settings-entitlements.
package plan

// Name is a plan's key, as stored.
type Name string

const (
	Free Name = "free"
	Pro  Name = "pro"
)

// Limits is what an account may have at once. Zero means no limit.
type Limits struct {
	ActiveLinks int `json:"active_links"`
	Calendars   int `json:"calendars"`
}

// Unlimited is no limit on anything: Pro, the operator's own account, and an install with
// no plans at all (self-hosted Calnode).
var Unlimited = Limits{}

var plans = map[Name]Limits{
	Free: {ActiveLinks: 10, Calendars: 1},
	Pro:  Unlimited,
}

// Known reports whether n is a plan.
func Known(n Name) bool { _, ok := plans[n]; return ok }

// For is what plan n allows. An unknown name is Free: never more than was paid for.
func For(n Name) Limits {
	if l, ok := plans[n]; ok {
		return l
	}
	return plans[Free]
}

// Label is the plan's name for people.
func (n Name) Label() string {
	if n == Pro {
		return "Pro"
	}
	return "Free"
}
