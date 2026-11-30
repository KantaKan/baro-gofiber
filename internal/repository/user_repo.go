package repository

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"

	"gofiber-baro/internal/domain"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type userRepository struct {
	collection *mongo.Collection
}

func NewUserRepository(db *mongo.Database) domain.UserRepository {
	return &userRepository{
		collection: db.Collection("users"),
	}
}

func (r *userRepository) FindByID(ctx interface{}, id primitive.ObjectID) (*domain.User, error) {
	c := ctx.(context.Context)
	var user domain.User
	err := r.collection.FindOne(c, bson.M{"_id": id}).Decode(&user)
	if err != nil {
		if err == mongo.ErrNoDocuments {
			return nil, domain.ErrUserNotFound
		}
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) FindByEmail(ctx interface{}, email string) (*domain.User, error) {
	c := ctx.(context.Context)
	var user domain.User
	err := r.collection.FindOne(c, bson.M{"email": email}).Decode(&user)
	if err != nil {
		if err == mongo.ErrNoDocuments {
			return nil, domain.ErrUserNotFound
		}
		log.Printf("FindByEmail error for %s: %v", email, err)
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) FindAll(ctx interface{}, filter domain.UserFilter, opts interface{}) ([]domain.User, int, error) {
	c := ctx.(context.Context)
	bsonFilter := r.buildFilter(filter)

	findOpts := options.Find()
	if opts != nil {
		if o, ok := opts.(*options.FindOptions); ok {
			findOpts = o
		}
	}

	cursor, err := r.collection.Find(c, bsonFilter, findOpts)
	if err != nil {
		log.Printf("Error fetching users: %v", err)
		return nil, 0, errors.New("error fetching users")
	}
	defer cursor.Close(c)

	var users []domain.User
	for cursor.Next(c) {
		var user domain.User
		if err := cursor.Decode(&user); err != nil {
			log.Printf("Error decoding user: %v", err)
			continue
		}
		users = append(users, user)
	}

	total, err := r.collection.CountDocuments(c, bsonFilter)
	if err != nil {
		return users, 0, nil
	}

	return users, int(total), nil
}

func (r *userRepository) Create(ctx interface{}, user *domain.User) error {
	c := ctx.(context.Context)
	user.ID = primitive.NewObjectID()
	_, err := r.collection.InsertOne(c, user)
	return err
}

func (r *userRepository) Update(ctx interface{}, id primitive.ObjectID, update interface{}) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": id}
	_, err := r.collection.UpdateOne(c, filter, bson.M{"$set": update})
	return err
}

func (r *userRepository) AddBadge(ctx interface{}, userID primitive.ObjectID, badge domain.Badge) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": userID}
	update := bson.M{"$push": bson.M{"badges": badge}}
	_, err := r.collection.UpdateOne(c, filter, update)
	return err
}

func (r *userRepository) GrantCosmetic(ctx interface{}, userID primitive.ObjectID, cosmeticID string) (bool, error) {
	c := ctx.(context.Context)
	result, err := r.collection.UpdateOne(
		c,
		bson.M{"_id": userID, "owned_cosmetic_ids": bson.M{"$ne": cosmeticID}},
		bson.M{"$addToSet": bson.M{"owned_cosmetic_ids": cosmeticID, "new_cosmetic_ids": cosmeticID}},
	)
	if err != nil {
		return false, err
	}
	return result.ModifiedCount == 1, nil
}

func (r *userRepository) RevokeCosmetic(ctx interface{}, userID primitive.ObjectID, cosmeticID, slot, legacyValue string) (bool, error) {
	c := ctx.(context.Context)
	result, err := r.collection.UpdateOne(
		c,
		bson.M{"_id": userID, "owned_cosmetic_ids": cosmeticID},
		bson.M{"$pull": bson.M{"owned_cosmetic_ids": cosmeticID, "new_cosmetic_ids": cosmeticID}},
	)
	if err != nil {
		return false, err
	}
	if result.ModifiedCount == 1 {
		_, err = r.collection.UpdateOne(
			c,
			bson.M{"_id": userID, "equipped_cosmetics." + slot: cosmeticID},
			bson.M{"$unset": bson.M{"equipped_cosmetics." + slot: ""}},
		)
		if err != nil {
			return true, err
		}
		if slot == "palette" || slot == "pot" {
			legacyField := "selected_" + slot
			_, err = r.collection.UpdateOne(
				c,
				bson.M{"_id": userID, legacyField: legacyValue},
				bson.M{"$unset": bson.M{legacyField: ""}},
			)
			if err != nil {
				return true, err
			}
		}
	}
	return result.ModifiedCount == 1, nil
}

func (r *userRepository) EquipCosmetic(ctx interface{}, userID primitive.ObjectID, cosmeticID, slot string, requiresOwnership bool) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": userID}
	if requiresOwnership {
		filter["owned_cosmetic_ids"] = cosmeticID
	}
	result, err := r.collection.UpdateOne(
		c,
		filter,
		bson.M{
			"$set":  bson.M{"equipped_cosmetics." + slot: cosmeticID},
			"$pull": bson.M{"new_cosmetic_ids": cosmeticID},
		},
	)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return errors.New("cosmetic is not owned")
	}
	return nil
}

func (r *userRepository) UnequipCosmetic(ctx interface{}, userID primitive.ObjectID, slot string) error {
	c := ctx.(context.Context)
	result, err := r.collection.UpdateOne(
		c,
		bson.M{"_id": userID},
		bson.M{"$unset": bson.M{"equipped_cosmetics." + slot: ""}},
	)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) ensureCanonicalCareEnergy(ctx context.Context, userID primitive.ObjectID) error {
	fields := [][2]string{
		{"care_energy_balance", "fertilizer_balance"},
		{"care_energy_log", "fertilizer_log"},
	}
	for _, fieldsPair := range fields {
		canonical := fieldsPair[0]
		legacy := fieldsPair[1]
		_, err := r.collection.UpdateOne(
			ctx,
			bson.M{"_id": userID, canonical: bson.M{"$exists": false}, legacy: bson.M{"$exists": true}},
			mongo.Pipeline{
				bson.D{{Key: "$set", Value: bson.M{canonical: "$" + legacy}}},
				bson.D{{Key: "$unset", Value: legacy}},
			},
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *userRepository) GrantCareEnergy(ctx interface{}, userID primitive.ObjectID, amount int, note, grantedBy string) error {
	c := ctx.(context.Context)
	if err := r.ensureCanonicalCareEnergy(c, userID); err != nil {
		return err
	}
	entry := domain.CareEnergyLogEntry{
		ID:        primitive.NewObjectID(),
		Kind:      "grant",
		Amount:    amount,
		Note:      note,
		GrantedBy: grantedBy,
		CreatedAt: time.Now(),
	}
	filter := bson.M{"_id": userID}
	update := bson.M{
		"$inc":  bson.M{"care_energy_balance": amount},
		"$push": bson.M{"care_energy_log": entry},
	}
	result, err := r.collection.UpdateOne(c, filter, update)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) UseCareEnergyProtect(ctx interface{}, userID primitive.ObjectID, dateStr string) error {
	c := ctx.(context.Context)
	if err := r.ensureCanonicalCareEnergy(c, userID); err != nil {
		return err
	}
	filter := bson.M{
		"_id":                 userID,
		"care_energy_balance": bson.M{"$gte": 1},
		"care_energy_log": bson.M{
			"$not": bson.M{"$elemMatch": bson.M{"kind": "protect", "relatedDate": dateStr}},
		},
	}
	entry := domain.CareEnergyLogEntry{
		ID:          primitive.NewObjectID(),
		Kind:        "protect",
		Amount:      1,
		RelatedDate: dateStr,
		CreatedAt:   time.Now(),
	}
	update := bson.M{
		"$inc":  bson.M{"care_energy_balance": -1},
		"$push": bson.M{"care_energy_log": entry},
	}
	result, err := r.collection.UpdateOne(c, filter, update)
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		exists, checkErr := r.hasProtectedDate(c, userID, dateStr)
		if checkErr == nil && exists {
			return domain.ErrDateAlreadyProtected
		}
		return domain.ErrInsufficientCareEnergy
	}
	return nil
}

func (r *userRepository) UseCareEnergyFeed(ctx interface{}, userID primitive.ObjectID, quantity, points int) error {
	c := ctx.(context.Context)
	if err := r.ensureCanonicalCareEnergy(c, userID); err != nil {
		return err
	}
	filter := bson.M{
		"_id":                 userID,
		"care_energy_balance": bson.M{"$gte": quantity},
	}
	entry := domain.CareEnergyLogEntry{
		ID:        primitive.NewObjectID(),
		Kind:      "feed",
		Amount:    points,
		CreatedAt: time.Now(),
	}
	update := bson.M{
		"$inc":  bson.M{"care_energy_balance": -quantity, "growth_points": points},
		"$push": bson.M{"care_energy_log": entry},
	}
	result, err := r.collection.UpdateOne(c, filter, update)
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return domain.ErrInsufficientCareEnergy
	}
	return nil
}

func (r *userRepository) UseCareEnergyCharacter(ctx interface{}, userID primitive.ObjectID, effect string) error {
	c := ctx.(context.Context)
	if err := r.ensureCanonicalCareEnergy(c, userID); err != nil {
		return err
	}
	now := time.Now().UTC()
	entry := domain.CareEnergyLogEntry{ID: primitive.NewObjectID(), Kind: "character-care", Amount: 1, Note: effect, CreatedAt: now}
	result, err := r.collection.UpdateOne(c, bson.M{"_id": userID, "deleted": bson.M{"$ne": true}, "care_energy_balance": bson.M{"$gte": 1}}, bson.M{
		"$inc":  bson.M{"care_energy_balance": -1, "character_care_count": 1},
		"$set":  bson.M{"last_cared_at": now},
		"$push": bson.M{"care_energy_log": entry},
	})
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return domain.ErrInsufficientCareEnergy
	}
	return nil
}

// ponytail: no txn - compensating refund on credit failure; use a mongo session if gifts ever batch
func (r *userRepository) GiftCareEnergy(ctx interface{}, giverID, recipientID primitive.ObjectID, quantity, points int, note string) error {
	c := ctx.(context.Context)
	if err := r.ensureCanonicalCareEnergy(c, giverID); err != nil {
		return err
	}
	if err := r.ensureCanonicalCareEnergy(c, recipientID); err != nil {
		return err
	}

	giftEntry := domain.CareEnergyLogEntry{
		ID:        primitive.NewObjectID(),
		Kind:      "gift",
		Amount:    quantity,
		Note:      note,
		CreatedAt: time.Now(),
	}
	debit := bson.M{
		"$inc":  bson.M{"care_energy_balance": -quantity},
		"$push": bson.M{"care_energy_log": giftEntry},
	}
	debited, err := r.collection.UpdateOne(c, bson.M{
		"_id":                 giverID,
		"care_energy_balance": bson.M{"$gte": quantity},
	}, debit)
	if err != nil {
		return err
	}
	if debited.ModifiedCount == 0 {
		return domain.ErrInsufficientCareEnergy
	}

	credit := bson.M{
		"$inc": bson.M{"growth_points": points},
		"$push": bson.M{"care_energy_log": domain.CareEnergyLogEntry{
			ID:        primitive.NewObjectID(),
			Kind:      "gifted",
			Amount:    points,
			GrantedBy: giverID.Hex(),
			CreatedAt: time.Now(),
		}},
	}
	credited, credErr := r.collection.UpdateOne(c, bson.M{"_id": recipientID}, credit)
	if credErr == nil && credited.MatchedCount == 0 {
		credErr = domain.ErrUserNotFound
	}
	if credErr != nil {
		_, _ = r.collection.UpdateOne(c, bson.M{"_id": giverID}, bson.M{
			"$inc":  bson.M{"care_energy_balance": quantity},
			"$pull": bson.M{"care_energy_log": bson.M{"_id": giftEntry.ID}},
		})
		return credErr
	}

	return nil
}

// ponytail: no txn - compensating refund on credit failure; use a mongo session if rescues ever batch
func (r *userRepository) RescueCareEnergy(ctx interface{}, giverID, recipientID primitive.ObjectID, dateStr, note string) error {
	c := ctx.(context.Context)
	if err := r.ensureCanonicalCareEnergy(c, giverID); err != nil {
		return err
	}
	if err := r.ensureCanonicalCareEnergy(c, recipientID); err != nil {
		return err
	}

	spendEntry := domain.CareEnergyLogEntry{
		ID:          primitive.NewObjectID(),
		Kind:        "rescue",
		Amount:      1,
		RelatedDate: dateStr,
		Note:        note,
		CreatedAt:   time.Now(),
	}
	debited, err := r.collection.UpdateOne(c, bson.M{
		"_id":                 giverID,
		"care_energy_balance": bson.M{"$gte": 1},
	}, bson.M{
		"$inc":  bson.M{"care_energy_balance": -1},
		"$push": bson.M{"care_energy_log": spendEntry},
	})
	if err != nil {
		return err
	}
	if debited.ModifiedCount == 0 {
		return domain.ErrInsufficientCareEnergy
	}

	// Same shape as UseCareEnergyProtect so the recipient's streak math and the
	// "already protected" guard stay identical whether they paid or a genmate did.
	protected, credErr := r.collection.UpdateOne(c, bson.M{
		"_id": recipientID,
		"care_energy_log": bson.M{
			"$not": bson.M{"$elemMatch": bson.M{"kind": "protect", "relatedDate": dateStr}},
		},
	}, bson.M{
		"$push": bson.M{"care_energy_log": domain.CareEnergyLogEntry{
			ID:          primitive.NewObjectID(),
			Kind:        "protect",
			Amount:      1,
			RelatedDate: dateStr,
			GrantedBy:   giverID.Hex(),
			CreatedAt:   time.Now(),
		}},
	})
	if credErr == nil && protected.ModifiedCount == 0 {
		credErr = domain.ErrDateAlreadyProtected
		if exists, checkErr := r.hasProtectedDate(c, recipientID, dateStr); checkErr == nil && !exists {
			credErr = domain.ErrUserNotFound
		}
	}
	if credErr != nil {
		_, _ = r.collection.UpdateOne(c, bson.M{"_id": giverID}, bson.M{
			"$inc":  bson.M{"care_energy_balance": 1},
			"$pull": bson.M{"care_energy_log": bson.M{"_id": spendEntry.ID}},
		})
		return credErr
	}

	return nil
}

func (r *userRepository) hasProtectedDate(ctx context.Context, userID primitive.ObjectID, dateStr string) (bool, error) {
	count, err := r.collection.CountDocuments(ctx, bson.M{
		"_id":             userID,
		"care_energy_log": bson.M{"$elemMatch": bson.M{"kind": "protect", "relatedDate": dateStr}},
	})
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// reflectionFeedbackUpdate sets the reply with who wrote it and when; a blank reply clears all of it.
func reflectionFeedbackUpdate(feedback string, author domain.FeedbackAuthor) bson.M {
	const p = "reflections.$."
	if strings.TrimSpace(feedback) == "" {
		return bson.M{
			"$set":   bson.M{p + "admin_feedback": ""},
			"$unset": bson.M{p + "admin_feedback_by": "", p + "admin_feedback_name": "", p + "admin_feedback_at": "", p + "admin_feedback_avatar": ""},
		}
	}
	if author.ID == "" {
		// replier unknown: don't keep a previous replier's name or face on this reply
		return bson.M{
			"$set":   bson.M{p + "admin_feedback": feedback, p + "admin_feedback_at": author.At},
			"$unset": bson.M{p + "admin_feedback_by": "", p + "admin_feedback_name": "", p + "admin_feedback_avatar": ""},
		}
	}
	set := bson.M{p + "admin_feedback": feedback, p + "admin_feedback_by": author.ID, p + "admin_feedback_name": author.Name, p + "admin_feedback_at": author.At}
	if author.Avatar != nil {
		set[p+"admin_feedback_avatar"] = author.Avatar
		return bson.M{"$set": set}
	}
	return bson.M{"$set": set, "$unset": bson.M{p + "admin_feedback_avatar": ""}}
}

func (r *userRepository) UpdateReflectionFeedback(ctx interface{}, userID, reflectionID primitive.ObjectID, feedback string, author domain.FeedbackAuthor) error {
	c := ctx.(context.Context)
	filter := bson.M{
		"_id":             userID,
		"reflections._id": reflectionID,
	}
	update := reflectionFeedbackUpdate(feedback, author)
	result, err := r.collection.UpdateOne(c, filter, update)
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return errors.New("user or reflection not found")
	}
	return nil
}

// EditOwnReflection replaces a reflection's content only while it has no TA reply, so a reply
// that lands between the check and the write is never left answering different text.
func (r *userRepository) EditOwnReflection(ctx interface{}, userID, reflectionID primitive.ObjectID, content domain.ReflectionContent) error {
	c := ctx.(context.Context)
	filter := bson.M{
		"_id":         userID,
		"reflections": bson.M{"$elemMatch": bson.M{"_id": reflectionID, "admin_feedback": bson.M{"$in": bson.A{nil, ""}}}},
	}
	res, err := r.collection.UpdateOne(c, filter, bson.M{"$set": bson.M{"reflections.$.reflection": content}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return errors.New("reflection was replied to or not found")
	}
	return nil
}

func (r *userRepository) buildFilter(filter domain.UserFilter) bson.M {
	bsonFilter := bson.M{}

	if filter.Cohort > 0 {
		bsonFilter["cohort_number"] = filter.Cohort
	}
	if filter.Role != "" {
		bsonFilter["role"] = filter.Role
	}
	if filter.Email != "" {
		bsonFilter["email"] = filter.Email
	}
	if filter.Search != "" {
		escapedSearch := regexp.QuoteMeta(filter.Search)
		bsonFilter["$or"] = []bson.M{
			{"first_name": bson.M{"$regex": escapedSearch, "$options": "i"}},
			{"last_name": bson.M{"$regex": escapedSearch, "$options": "i"}},
			{"email": bson.M{"$regex": escapedSearch, "$options": "i"}},
		}
	}
	if filter.ExcludeAttendanceStatus != "" {
		statuses := strings.Split(filter.ExcludeAttendanceStatus, ",")
		if len(statuses) == 1 {
			bsonFilter["attendance_status"] = bson.M{"$ne": statuses[0]}
		} else {
			bsonFilter["attendance_status"] = bson.M{"$nin": statuses}
		}
	}

	return bsonFilter
}

func (r *userRepository) CreateReflection(ctx interface{}, userID primitive.ObjectID, reflection domain.Reflection) error {
	c := ctx.(context.Context)
	reflection.ID = primitive.NewObjectID()

	pipeline := mongo.Pipeline{
		{{Key: "$set", Value: bson.D{
			{Key: "reflections", Value: bson.D{
				{Key: "$ifNull", Value: bson.A{"$reflections", bson.A{}}},
			}},
		}}},
	}
	r.collection.UpdateOne(c, bson.M{"_id": userID}, pipeline)

	filter := bson.M{"_id": userID}
	update := bson.M{"$push": bson.M{"reflections": reflection}}
	_, err := r.collection.UpdateOne(c, filter, update)
	return err
}

func (r *userRepository) AddProfileComment(ctx interface{}, userID primitive.ObjectID, comment domain.ProfileComment) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": userID}

	if comment.ParentID != nil && !comment.ParentID.IsZero() {
		// Add reply to existing comment using array filters
		filter["profile_comments._id"] = comment.ParentID
		update := bson.M{
			"$push": bson.M{"profile_comments.$.replies": comment},
		}
		_, err := r.collection.UpdateOne(c, filter, update)
		return err
	}

	// Add new root comment
	update := bson.M{"$push": bson.M{"profile_comments": comment}}
	_, err := r.collection.UpdateOne(c, filter, update)
	return err
}

func (r *userRepository) DeleteProfileComment(ctx interface{}, userID primitive.ObjectID, commentID primitive.ObjectID) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": userID}

	// First try to delete from top-level comments
	update := bson.M{"$pull": bson.M{"profile_comments": bson.M{"_id": commentID}}}
	result, err := r.collection.UpdateOne(c, filter, update)
	if err != nil {
		return err
	}

	if result.ModifiedCount > 0 {
		return nil
	}

	// If not found in top-level, try to delete from replies (nested)
	updateReplies := bson.M{"$pull": bson.M{"profile_comments.$[].replies": bson.M{"_id": commentID}}}
	_, err = r.collection.UpdateOne(c, filter, updateReplies)
	return err
}

func (r *userRepository) AddProfileReaction(ctx interface{}, userID primitive.ObjectID, reaction domain.Reaction) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": userID}

	// First, remove any existing reaction by this user
	pull := bson.M{"$pull": bson.M{"profile_reactions": bson.M{"userId": reaction.UserID}}}
	_, err := r.collection.UpdateOne(c, filter, pull)
	if err != nil {
		return err
	}

	// Then, push the new reaction
	update := bson.M{"$push": bson.M{"profile_reactions": reaction}}
	_, err = r.collection.UpdateOne(c, filter, update)
	return err
}

func (r *userRepository) AddPlantReaction(ctx interface{}, userID primitive.ObjectID, reaction domain.Reaction) error {
	c := ctx.(context.Context)
	filter := bson.M{"_id": userID}

	// First, remove any existing reaction by this user
	pull := bson.M{"$pull": bson.M{"plant_reactions": bson.M{"userId": reaction.UserID}}}
	_, err := r.collection.UpdateOne(c, filter, pull)
	if err != nil {
		return err
	}

	// Then, push the new reaction
	update := bson.M{"$push": bson.M{"plant_reactions": reaction}}
	_, err = r.collection.UpdateOne(c, filter, update)
	return err
}

// reflectionsView keeps each learner's last n reflections; only those written for textDay keep
// their text, the rest keep day, date and barometer.
func reflectionsView(n int, textDay string) bson.M {
	if textDay == "" {
		textDay = "-"
	}
	day := bson.M{"$cond": bson.A{
		bson.M{"$gt": bson.A{bson.M{"$ifNull": bson.A{"$$r.day", ""}}, ""}},
		"$$r.day",
		bson.M{"$dateToString": bson.M{"format": "%Y-%m-%d", "onNull": "",
			"date": bson.M{"$convert": bson.M{"input": "$$r.date", "to": "date", "onError": nil, "onNull": nil}}}},
	}}
	return bson.M{"$map": bson.M{
		"input": bson.M{"$slice": bson.A{bson.M{"$ifNull": bson.A{"$reflections", bson.A{}}}, -n}},
		"as":    "r",
		"in": bson.M{"$cond": bson.A{
			bson.M{"$eq": bson.A{day, textDay}},
			"$$r",
			bson.M{"day": "$$r.day", "date": "$$r.date", "reflection": bson.M{"barometer": "$$r.reflection.barometer"}},
		}},
	}}
}

func (r *userRepository) FindCohortLearnersWithReflections(ctx interface{}, cohort int, fields bson.M, n int, textDay string) ([]domain.User, error) {
	c := ctx.(context.Context)
	project := bson.M{"reflections": reflectionsView(n, textDay)}
	for k, v := range fields {
		project[k] = v
	}
	cur, err := r.collection.Aggregate(c, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"cohort_number": cohort, "role": "learner"}}},
		{{Key: "$sort", Value: bson.D{{Key: "jsd_number", Value: 1}}}},
		{{Key: "$limit", Value: 1000}},
		{{Key: "$project", Value: project}},
	})
	if err != nil {
		return nil, err
	}
	var out []domain.User
	if err := cur.All(c, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *userRepository) FindByIDWithFields(ctx interface{}, id primitive.ObjectID, projection bson.M) (*domain.User, error) {
	c := ctx.(context.Context)
	var user domain.User
	err := r.collection.FindOne(c, bson.M{"_id": id}, options.FindOne().SetProjection(projection)).Decode(&user)
	if err == mongo.ErrNoDocuments {
		return nil, domain.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) BadgeLibrary(ctx interface{}, cohort int) ([]domain.BadgeSummary, error) {
	c := ctx.(context.Context)
	cur, err := r.collection.Aggregate(c, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"cohort_number": cohort, "role": "learner"}}},
		{{Key: "$unwind", Value: "$badges"}},
		{{Key: "$sort", Value: bson.M{"badges.awardedAt": -1}}},
		{{Key: "$group", Value: bson.M{
			"_id":         "$badges.name",
			"emoji":       bson.M{"$first": "$badges.emoji"},
			"imageUrl":    bson.M{"$first": "$badges.imageUrl"},
			"color":       bson.M{"$first": "$badges.color"},
			"people":      bson.M{"$addToSet": "$_id"},
			"lastAwarded": bson.M{"$max": "$badges.awardedAt"},
		}}},
		{{Key: "$addFields", Value: bson.M{"holders": bson.M{"$size": "$people"}}}},
		{{Key: "$sort", Value: bson.M{"lastAwarded": -1}}},
	})
	if err != nil {
		return nil, err
	}
	out := []domain.BadgeSummary{}
	return out, cur.All(c, &out)
}

func (r *userRepository) SetBadgePicture(ctx interface{}, cohort int, name, imageUrl string) (int64, error) {
	c := ctx.(context.Context)
	res, err := r.collection.UpdateMany(c,
		bson.M{"cohort_number": cohort, "badges.name": name},
		bson.M{"$set": bson.M{"badges.$[b].imageUrl": imageUrl}},
		options.Update().SetArrayFilters(options.ArrayFilters{Filters: []interface{}{bson.M{"b.name": name}}}),
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}
