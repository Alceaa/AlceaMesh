package coordinator

import (
	"testing"
	"time"
)

func TestDeleteInvitationRemovesTheRecord(t *testing.T) {
	registry, err := NewRegistry(NewMemoryStore(), Options{Pool: "10.0.0.0/24", PresenceTTL: time.Minute})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	invitation, code, err := registry.CreateInvite("Дима", "", 1, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if code == "" {
		t.Fatal("CreateInvite returned an empty code")
	}

	if err := registry.DeleteInvitation(invitation.ID); err != nil {
		t.Fatalf("DeleteInvitation: %v", err)
	}
	invites, err := registry.Invites()
	if err != nil {
		t.Fatalf("Invites: %v", err)
	}
	if len(invites) != 0 {
		t.Errorf("invitations = %+v, want none after deletion", invites)
	}

	// удаление несуществующей записи не должно ломать панель
	if err := registry.DeleteInvitation(invitation.ID); err != nil {
		t.Errorf("second delete: %v", err)
	}
}
