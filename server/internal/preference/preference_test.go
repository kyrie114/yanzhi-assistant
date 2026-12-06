package preference_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/preference"
)

func TestPreferenceConfirmationIsolationAndDeletion(t *testing.T) {
	ctx := context.Background()
	svc := preference.NewService(preference.NewMemoryStore())

	ownerA := uuid.NewString()
	ownerB := uuid.NewString()

	// AC-29-01: detected/created candidate stays pending and is NOT active until confirmed
	if err := svc.ProposeFromText(ctx, ownerA, "以后用英文回答，叫我Alice"); err != nil {
		t.Fatalf("ProposeFromText: %v", err)
	}
	itemsA, err := svc.List(ctx, ownerA)
	if err != nil || len(itemsA) != 2 {
		t.Fatalf("expected 2 pending preferences for A, got len=%d err=%v", len(itemsA), err)
	}
	for _, item := range itemsA {
		if item.Status != preference.StatusPending {
			t.Fatalf("expected pending before confirmation, got %+v", item)
		}
	}

	confirmedBefore, err := svc.LoadConfirmed(ctx, ownerA)
	if err != nil {
		t.Fatalf("LoadConfirmed before: %v", err)
	}
	if confirmedBefore != "" {
		t.Fatalf("pending preference must not take effect before confirm, got %q", confirmedBefore)
	}

	// Cross-user cannot read, confirm, or delete A's preferences
	itemsB, err := svc.List(ctx, ownerB)
	if err != nil || len(itemsB) != 0 {
		t.Fatalf("expected empty list for user B, got %+v err=%v", itemsB, err)
	}
	if _, err := svc.Confirm(ctx, ownerB, itemsA[0].ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("cross-user Confirm got err=%v, want ErrNotFound", err)
	}
	if err := svc.Delete(ctx, ownerB, itemsA[0].ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("cross-user Delete got err=%v, want ErrNotFound", err)
	}

	// Confirm language preference -> active only for owner A
	var langID string
	for _, it := range itemsA {
		if it.Kind == preference.KindLanguage {
			langID = it.ID
		}
	}
	confirmedItem, err := svc.Confirm(ctx, ownerA, langID)
	if err != nil || confirmedItem.Status != preference.StatusConfirmed {
		t.Fatalf("Confirm language: item=%+v err=%v", confirmedItem, err)
	}
	activeA, err := svc.LoadConfirmed(ctx, ownerA)
	if err != nil || !strings.Contains(activeA, "英文") {
		t.Fatalf("expected active confirmed preference for A, got %q err=%v", activeA, err)
	}
	if activeB, _ := svc.LoadConfirmed(ctx, ownerB); activeB != "" {
		t.Fatalf("expected empty confirmed preference for B, got %q", activeB)
	}

	// AC-29-02: deleting confirmed preference stops it from being loaded
	if err := svc.Delete(ctx, ownerA, langID); err != nil {
		t.Fatalf("Delete confirmed pref: %v", err)
	}
	afterDelete, err := svc.LoadConfirmed(ctx, ownerA)
	if err != nil || afterDelete != "" {
		t.Fatalf("expected empty preferences after delete, got %q err=%v", afterDelete, err)
	}
}
