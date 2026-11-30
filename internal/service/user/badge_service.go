package user

import (
	"context"
	"log"
	"time"

	"gofiber-baro/internal/domain"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type badgeStore interface {
	AddBadge(ctx interface{}, userID primitive.ObjectID, badge domain.Badge) error
	BadgeLibrary(ctx interface{}, cohort int) ([]domain.BadgeSummary, error)
	SetBadgePicture(ctx interface{}, cohort int, name, imageUrl string) (int64, error)
}

type badgeNotifier interface {
	CreateUserNotification(userID primitive.ObjectID, title, message, link, linkText string) error
}

type BadgeService struct {
	users    badgeStore
	notifier badgeNotifier
}

func NewBadgeService(users badgeStore, notifier ...badgeNotifier) *BadgeService {
	s := &BadgeService{users: users}
	if len(notifier) > 0 {
		s.notifier = notifier[0]
	}
	return s
}

func (s *BadgeService) AwardBadge(userID primitive.ObjectID, b domain.Badge) error {
	b.ID = primitive.NewObjectID()
	b.AwardedAt = time.Now()
	if err := s.users.AddBadge(context.Background(), userID, b); err != nil {
		return err
	}
	if s.notifier != nil {
		msg := b.GivenBy + " gave you a badge."
		if b.Note != "" {
			msg = b.GivenBy + ": “" + b.Note + "”"
		}
		if err := s.notifier.CreateUserNotification(userID, "New badge: "+b.Name, msg, "/learner/my-profile", "See it"); err != nil {
			log.Printf("[WARN] badge notification for %s: %v", userID.Hex(), err)
		}
	}
	return nil
}

func (s *BadgeService) Library(cohort int) ([]domain.BadgeSummary, error) {
	return s.users.BadgeLibrary(context.Background(), cohort)
}

func (s *BadgeService) SetPicture(cohort int, name, imageUrl string) (int64, error) {
	return s.users.SetBadgePicture(context.Background(), cohort, name, imageUrl)
}
