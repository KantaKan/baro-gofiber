package user

import (
	"testing"

	"gofiber-baro/internal/domain"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type fakeBadgeStore struct{ added []domain.Badge }

func (f *fakeBadgeStore) AddBadge(_ interface{}, _ primitive.ObjectID, b domain.Badge) error {
	f.added = append(f.added, b)
	return nil
}
func (f *fakeBadgeStore) BadgeLibrary(_ interface{}, _ int) ([]domain.BadgeSummary, error) { return nil, nil }
func (f *fakeBadgeStore) SetBadgePicture(_ interface{}, _ int, _, _ string) (int64, error) { return 0, nil }

type fakeNotifier struct{ titles, messages []string }

func (f *fakeNotifier) CreateUserNotification(_ primitive.ObjectID, title, message, _, _ string) error {
	f.titles = append(f.titles, title)
	f.messages = append(f.messages, message)
	return nil
}

func TestAwardBadgeStoresNoteAndNotifies(t *testing.T) {
	store, note := &fakeBadgeStore{}, &fakeNotifier{}
	s := NewBadgeService(store, note)
	err := s.AwardBadge(primitive.NewObjectID(), domain.Badge{Name: "Hackathon", Emoji: "🚀", Note: "Clearest demo today", GivenBy: "Khru Fia"})
	if err != nil {
		t.Fatal(err)
	}
	got := store.added[0]
	if got.Note != "Clearest demo today" || got.GivenBy != "Khru Fia" || got.ID.IsZero() || got.AwardedAt.IsZero() {
		t.Fatalf("badge not filled in: %+v", got)
	}
	if len(note.titles) != 1 || note.titles[0] != "New badge: Hackathon" || note.messages[0] != "Khru Fia: “Clearest demo today”" {
		t.Fatalf("notification wrong: %v %v", note.titles, note.messages)
	}
}

func TestAwardBadgeWithoutNoteStillNotifies(t *testing.T) {
	note := &fakeNotifier{}
	_ = NewBadgeService(&fakeBadgeStore{}, note).AwardBadge(primitive.NewObjectID(), domain.Badge{Name: "Star", GivenBy: "Khru Bee"})
	if note.messages[0] != "Khru Bee gave you a badge." {
		t.Fatalf("got %q", note.messages[0])
	}
}
