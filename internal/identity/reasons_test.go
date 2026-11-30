package identity

import "testing"

func TestEveryReasonHasHumanText(t *testing.T) {
	reasons := []Reason{
		ReasonMalformed,
		ReasonUnknownDevice,
		ReasonRevoked,
		ReasonStale,
		ReasonReplay,
		ReasonBadSignature,
		ReasonSignatureRequired,
		ReasonAdminRequired,
		ReasonRateLimited,
		ReasonUnknownInvite,
		ReasonInviteExpired,
		ReasonInviteRevoked,
		ReasonInviteExhausted,
		ReasonUnknownClaim,
		ReasonClaimExpired,
		ReasonBadProof,
		ReasonBadSignKey,
		ReasonNotAttachable,
	}
	for _, reason := range reasons {
		text := reason.HumanText()
		if text == "" {
			t.Errorf("reason %q has no text for the user", reason)
		}
		if !hasCyrillic(text) {
			t.Errorf("reason %q must be explained in Russian, got %q", reason, text)
		}
	}

	if Reason("something_new").HumanText() != "" {
		t.Error("an unknown reason must stay untranslated so callers can decide")
	}
}

func hasCyrillic(value string) bool {
	for _, symbol := range value {
		if symbol >= 'А' && symbol <= 'я' {
			return true
		}
	}
	return false
}

func TestInviteReasonsAreDistinct(t *testing.T) {
	all := map[Reason]bool{}
	for _, reason := range []Reason{
		ReasonUnknownInvite,
		ReasonInviteExpired,
		ReasonInviteRevoked,
		ReasonInviteExhausted,
	} {
		if all[reason] {
			t.Errorf("reason %q is used twice", reason)
		}
		all[reason] = true
	}
	if ReasonUnknownInvite != Reason("unknown_invite") {
		t.Errorf("reason %q must match the wire value", ReasonUnknownInvite)
	}
}
