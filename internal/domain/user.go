package domain

import (
	"encoding/json"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

var ErrUserNotFound = errors.New("user not found")
var ErrInsufficientCareEnergy = errors.New("insufficient Care Energy balance")
var ErrDateAlreadyProtected = errors.New("date already protected")

type Badge struct {
	ID        primitive.ObjectID `bson:"_id,omitempty" json:"_id,omitempty"`
	Type      string             `bson:"type" json:"type"`
	Name      string             `bson:"name" json:"name"`
	Emoji     string             `bson:"emoji" json:"emoji"`
	ImageUrl  string             `bson:"imageUrl,omitempty" json:"imageUrl,omitempty"`
	Color     string             `bson:"color,omitempty" json:"color,omitempty"`
	Style     string             `bson:"style,omitempty" json:"style,omitempty"`
	Note      string             `bson:"note,omitempty" json:"note,omitempty"`
	GivenBy   string             `bson:"givenBy,omitempty" json:"givenBy,omitempty"`
	AwardedAt time.Time          `bson:"awardedAt" json:"awardedAt"`
}

type BadgeSummary struct {
	Name        string    `bson:"_id" json:"name"`
	Emoji       string    `bson:"emoji" json:"emoji"`
	ImageUrl    string    `bson:"imageUrl" json:"imageUrl"`
	Color       string    `bson:"color" json:"color"`
	Holders     int       `bson:"holders" json:"holders"`
	LastAwarded time.Time `bson:"lastAwarded" json:"last_awarded"`
}

type CareEnergyLogEntry struct {
	ID          primitive.ObjectID `bson:"_id,omitempty" json:"_id,omitempty"`
	Kind        string             `bson:"kind" json:"kind"` // "grant" | "protect" | "feed"
	Amount      int                `bson:"amount" json:"amount"`
	RelatedDate string             `bson:"relatedDate,omitempty" json:"relatedDate,omitempty"` // "protect" only, YYYY-MM-DD
	Note        string             `bson:"note,omitempty" json:"note,omitempty"`
	GrantedBy   string             `bson:"grantedBy,omitempty" json:"grantedBy,omitempty"`
	CreatedAt   time.Time          `bson:"createdAt" json:"createdAt"`
}

type CareEnergyState struct {
	Balance     int                  `json:"balance"`
	Log         []CareEnergyLogEntry `json:"log"`
	CareCount   int                  `json:"character_care_count"`
	LastCaredAt *time.Time           `json:"last_cared_at,omitempty"`
}

type CharacterCareResult struct {
	Effect string          `json:"effect"`
	State  CareEnergyState `json:"state"`
}

type Reflection struct {
	ID             primitive.ObjectID `bson:"_id,omitempty" json:"_id"`
	Day            string             `bson:"day" json:"day"`
	UserID         primitive.ObjectID `bson:"user_id" json:"user_id"`
	Date           time.Time          `bson:"date" json:"date"`
	CreatedAt      time.Time          `bson:"createdAt" json:"createdAt"`
	ReflectionData ReflectionContent  `bson:"reflection" json:"reflection"`
	AdminFeedback  string             `bson:"admin_feedback,omitempty" json:"admin_feedback,omitempty"`
	// who wrote the reply (user id and their Zoom name or first name) and when
	AdminFeedbackBy   string     `bson:"admin_feedback_by,omitempty" json:"admin_feedback_by,omitempty"`
	AdminFeedbackName string     `bson:"admin_feedback_name,omitempty" json:"admin_feedback_name,omitempty"`
	AdminFeedbackAt   *time.Time `bson:"admin_feedback_at,omitempty" json:"admin_feedback_at,omitempty"`
	// the replier's avatar when they replied, so learners see the face they chose
	AdminFeedbackAvatar *Avatar          `bson:"admin_feedback_avatar,omitempty" json:"admin_feedback_avatar,omitempty"`
	RewardBoxes         []TeacherGiftBox `bson:"-" json:"reward_boxes,omitempty"`
	RewardWarning       string           `bson:"-" json:"reward_warning,omitempty"`
}

func (r Reflection) MarshalJSON() ([]byte, error) {
	type Alias Reflection
	thailandLoc, _ := time.LoadLocation("Asia/Bangkok")
	return json.Marshal(&struct {
		Date      string `json:"date"`
		CreatedAt string `json:"createdAt"`
		*Alias
	}{
		Date:      r.Date.In(thailandLoc).Format(time.RFC3339),
		CreatedAt: r.CreatedAt.In(thailandLoc).Format(time.RFC3339),
		Alias:     (*Alias)(&r),
	})
}

// FeedbackAuthor is the staff member replying to a reflection.
type FeedbackAuthor struct {
	ID     string
	Name   string
	At     time.Time
	Avatar *Avatar
}

type ReflectionContent struct {
	TechSessions    SessionDetails `bson:"tech_sessions" json:"tech_sessions"`
	NonTechSessions SessionDetails `bson:"non_tech_sessions" json:"non_tech_sessions"`
	Barometer       string         `bson:"barometer" json:"barometer"`
}

type SessionDetails struct {
	SessionName []string `bson:"session_name" json:"session_name"`
	Happy       string   `bson:"happy" json:"happy"`
	Improve     string   `bson:"improve" json:"improve"`
}

type ProfileComment struct {
	ID        primitive.ObjectID  `bson:"_id,omitempty" json:"id,omitempty"`
	UserID    primitive.ObjectID  `bson:"userId" json:"userId"`
	ZoomName  string              `bson:"zoomName" json:"zoomName"`
	Cohort    int                 `bson:"cohort" json:"cohort"`
	Content   string              `bson:"content" json:"content"`
	ParentID  *primitive.ObjectID `bson:"parentId,omitempty" json:"parentId,omitempty"`
	Replies   []ProfileComment    `bson:"replies,omitempty" json:"replies,omitempty"`
	CreatedAt time.Time           `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time           `bson:"updatedAt" json:"updatedAt"`
}

type User struct {
	ID                 primitive.ObjectID `bson:"_id,omitempty" json:"_id"`
	JSDNumber          string             `bson:"jsd_number" json:"jsd_number"`
	FirstName          string             `bson:"first_name" json:"first_name"`
	LastName           string             `bson:"last_name" json:"last_name"`
	Email              string             `bson:"email" json:"email"`
	CohortNumber       int                `bson:"cohort_number" json:"cohort_number"`
	Reflections        []Reflection       `bson:"reflections" json:"reflections"`
	Password           string             `bson:"password,omitempty" json:"password,omitempty"`
	MustChangePassword bool               `bson:"must_change_password,omitempty" json:"must_change_password,omitempty"`
	Role               string             `bson:"role" json:"role"`
	// Staff only (role "admin"): owner | admin | ta | viewer; empty = owner (accounts from before roles).
	StaffRole          string               `bson:"staff_role,omitempty" json:"staff_role,omitempty"`
	StaffCohorts       []int                `bson:"staff_cohorts,omitempty" json:"staff_cohorts,omitempty"`
	StaffGroups        []string             `bson:"staff_groups,omitempty" json:"staff_groups,omitempty"`
	StartupStoryOptOut bool                 `bson:"startup_story_opt_out,omitempty" json:"startup_story_opt_out,omitempty"`
	ProjectGroup       string               `bson:"project_group" json:"project_group"`
	GenmateGroup       string               `bson:"genmate_group" json:"genmate_group"`
	ZoomName           string               `bson:"zoom_name" json:"zoom_name"`
	SlackID            string               `bson:"slack_id,omitempty" json:"slack_id,omitempty"`
	Badges             []Badge              `bson:"badges,omitempty" json:"badges,omitempty"`
	SalesforceID       string               `bson:"salesforce_id,omitempty" json:"salesforce_id,omitempty"`
	AttendanceStatus   string               `bson:"attendance_status,omitempty" json:"attendance_status,omitempty"`
	ProfileComments    []ProfileComment     `bson:"profile_comments,omitempty" json:"profile_comments,omitempty"`
	ProfileReactions   []Reaction           `bson:"profile_reactions,omitempty" json:"profile_reactions,omitempty"`
	PlantReactions     []Reaction           `bson:"plant_reactions,omitempty" json:"plant_reactions,omitempty"`
	Bio                string               `bson:"bio,omitempty" json:"bio,omitempty"`
	SocialLinks        SocialLinks          `bson:"social_links,omitempty" json:"social_links,omitempty"`
	PinnedBadgeIDs     []primitive.ObjectID `bson:"pinned_badge_ids,omitempty" json:"pinned_badge_ids,omitempty"`
	SelectedPalette    string               `bson:"selected_palette,omitempty" json:"selected_palette,omitempty"`
	SelectedSpecies    string               `bson:"selected_species,omitempty" json:"selected_species,omitempty"`
	SelectedPot        string               `bson:"selected_pot,omitempty" json:"selected_pot,omitempty"`
	SelectedLeaf       string               `bson:"selected_leaf,omitempty" json:"selected_leaf,omitempty"`
	SelectedFlower     string               `bson:"selected_flower,omitempty" json:"selected_flower,omitempty"`
	SelectedStem       string               `bson:"selected_stem,omitempty" json:"selected_stem,omitempty"`
	OwnedCosmeticIDs   []string             `bson:"owned_cosmetic_ids,omitempty" json:"owned_cosmetic_ids,omitempty"`
	NewCosmeticIDs     []string             `bson:"new_cosmetic_ids,omitempty" json:"new_cosmetic_ids,omitempty"`
	EquippedCosmetics  map[string]string    `bson:"equipped_cosmetics,omitempty" json:"equipped_cosmetics,omitempty"`
	Deleted            bool                 `bson:"deleted,omitempty" json:"deleted,omitempty"`
	DeletedAt          *time.Time           `bson:"deleted_at,omitempty" json:"deleted_at,omitempty"`
	CareEnergyBalance  int                  `bson:"care_energy_balance,omitempty" json:"care_energy_balance,omitempty"`
	GrowthPoints       int                  `bson:"growth_points,omitempty" json:"growth_points,omitempty"`
	CareEnergyLog      []CareEnergyLogEntry `bson:"care_energy_log,omitempty" json:"care_energy_log,omitempty"`
	GiftBoxes          []TeacherGiftBox     `bson:"gift_boxes,omitempty" json:"gift_boxes,omitempty"`
	CharacterCareCount int                  `bson:"character_care_count,omitempty" json:"character_care_count,omitempty"`
	LastCaredAt        *time.Time           `bson:"last_cared_at,omitempty" json:"last_cared_at,omitempty"`
	CheckinStyle       string               `bson:"checkin_style,omitempty" json:"checkin_style,omitempty"`
	CheckinRandom      bool                 `bson:"checkin_random,omitempty" json:"checkin_random,omitempty"`
	JourneyQuoteID     string               `bson:"journey_quote_id,omitempty" json:"journey_quote_id,omitempty"`
	TourSeenAt         *time.Time           `bson:"tour_seen_at,omitempty" json:"tour_seen_at,omitempty"`
	Avatar             *Avatar              `bson:"avatar,omitempty" json:"avatar,omitempty"`
	Skills             []string             `bson:"skills,omitempty" json:"skills,omitempty"`
}

func (u *User) UnmarshalBSON(data []byte) error {
	type storedUser User
	var decoded storedUser
	if err := bson.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*u = User(decoded)
	raw := bson.Raw(data)
	if _, err := raw.LookupErr("care_energy_balance"); err != nil {
		if legacy, legacyErr := raw.LookupErr("fertilizer_balance"); legacyErr == nil {
			if decodeErr := legacy.Unmarshal(&u.CareEnergyBalance); decodeErr != nil {
				return decodeErr
			}
		}
	}
	if _, err := raw.LookupErr("care_energy_log"); err != nil {
		if legacy, legacyErr := raw.LookupErr("fertilizer_log"); legacyErr == nil {
			if decodeErr := legacy.Unmarshal(&u.CareEnergyLog); decodeErr != nil {
				return decodeErr
			}
		}
	}
	return nil
}

// UserSafe is a restricted version of User for non-admin users
// Only contains public-safe fields like name, avatar, badges
type UserSafe struct {
	ID                primitive.ObjectID   `json:"_id"`
	JSDNumber         string               `json:"jsd_number"`
	FirstName         string               `json:"first_name"`
	LastName          string               `json:"last_name"`
	CohortNumber      int                  `json:"cohort_number"`
	ProjectGroup      string               `json:"project_group"`
	GenmateGroup      string               `json:"genmate_group"`
	ZoomName          string               `json:"zoom_name"`
	Badges            []Badge              `json:"badges,omitempty"`
	Bio               string               `json:"bio,omitempty"`
	SocialLinks       SocialLinks          `json:"social_links,omitempty"`
	PinnedBadgeIDs    []primitive.ObjectID `json:"pinned_badge_ids,omitempty"`
	ProfileComments   []ProfileComment     `json:"profile_comments,omitempty"`
	ProfileReactions  []Reaction           `json:"profile_reactions,omitempty"`
	PlantReactions    []Reaction           `json:"plant_reactions,omitempty"`
	SelectedPalette   string               `json:"selected_palette,omitempty"`
	SelectedSpecies   string               `json:"selected_species,omitempty"`
	SelectedPot       string               `json:"selected_pot,omitempty"`
	SelectedLeaf      string               `json:"selected_leaf,omitempty"`
	SelectedFlower    string               `json:"selected_flower,omitempty"`
	SelectedStem      string               `json:"selected_stem,omitempty"`
	EquippedCosmetics map[string]string    `json:"equipped_cosmetics,omitempty"`
	CareEnergyBalance int                  `json:"care_energy_balance,omitempty"`
	GrowthPoints      int                  `json:"growth_points,omitempty"`
	CareEnergyLog     []CareEnergyLogEntry `json:"care_energy_log,omitempty"`
	Avatar            *Avatar              `json:"avatar,omitempty"`
	Skills            []string             `json:"skills,omitempty"`
}

// ToSafe converts a User to UserSafe for non-admin responses
func (u *User) ToSafe() UserSafe {
	return UserSafe{
		ID:                u.ID,
		JSDNumber:         u.JSDNumber,
		FirstName:         u.FirstName,
		LastName:          u.LastName,
		CohortNumber:      u.CohortNumber,
		ProjectGroup:      u.ProjectGroup,
		GenmateGroup:      u.GenmateGroup,
		ZoomName:          u.ZoomName,
		Badges:            u.Badges,
		Bio:               u.Bio,
		SocialLinks:       u.SocialLinks,
		PinnedBadgeIDs:    u.PinnedBadgeIDs,
		ProfileComments:   u.ProfileComments,
		ProfileReactions:  u.ProfileReactions,
		PlantReactions:    u.PlantReactions,
		SelectedPalette:   u.SelectedPalette,
		SelectedSpecies:   u.SelectedSpecies,
		SelectedPot:       u.SelectedPot,
		SelectedLeaf:      u.SelectedLeaf,
		SelectedFlower:    u.SelectedFlower,
		SelectedStem:      u.SelectedStem,
		EquippedCosmetics: u.EquippedCosmetics,
		CareEnergyBalance: u.CareEnergyBalance,
		GrowthPoints:      u.GrowthPoints,
		CareEnergyLog:     u.CareEnergyLog,
		Avatar:            u.Avatar,
		Skills:            u.Skills,
	}
}

type SocialLinks struct {
	Instagram string `bson:"instagram,omitempty" json:"instagram,omitempty"`
	LinkedIn  string `bson:"linkedin,omitempty" json:"linkedin,omitempty"`
	GitHub    string `bson:"github,omitempty" json:"github,omitempty"`
}

type ReflectionWithUser struct {
	ID         primitive.ObjectID `json:"id" bson:"_id"`
	FirstName  string             `bson:"first_name"`
	LastName   string             `bson:"last_name"`
	JsdNumber  string             `bson:"jsd_number"`
	Date       time.Time          `bson:"date"`
	Reflection ReflectionContent  `bson:"reflection"`
}

type EmojiZoneEntry struct {
	Date string `json:"date"`
	Zone string `json:"zone"`
}

type EmojiZoneTableData struct {
	ZoomName string           `json:"zoomname"`
	Entries  []EmojiZoneEntry `json:"entries"`
}

type WeeklySummary struct {
	WeekStartDate       string        `json:"week_start_date"`
	WeekEndDate         string        `json:"week_end_date"`
	StressedStudents    []StudentInfo `json:"stressed_students"`
	OverwhelmedStudents []StudentInfo `json:"overwhelmed_students"`
}

type StudentInfo struct {
	UserID    string    `bson:"user_id" json:"user_id"`
	FirstName string    `bson:"first_name" json:"first_name"`
	LastName  string    `bson:"last_name" json:"last_name"`
	ZoomName  string    `bson:"zoom_name" json:"zoom_name"`
	JsdNumber string    `bson:"jsd_number" json:"jsd_number"`
	Barometer string    `bson:"barometer" json:"barometer"`
	Date      time.Time `bson:"date" json:"date"`
}

type UserFilter struct {
	Cohort                  int
	Role                    string
	Email                   string
	Search                  string
	ExcludeAttendanceStatus string // Comma-separated statuses to exclude, e.g., "dropout,dismissed"
}

type UserRepository interface {
	FindByID(ctx interface{}, id primitive.ObjectID) (*User, error)
	FindByEmail(ctx interface{}, email string) (*User, error)
	FindAll(ctx interface{}, filter UserFilter, opts interface{}) ([]User, int, error)
	Create(ctx interface{}, user *User) error
	Update(ctx interface{}, id primitive.ObjectID, update interface{}) error
	AddBadge(ctx interface{}, userID primitive.ObjectID, badge Badge) error
	BadgeLibrary(ctx interface{}, cohort int) ([]BadgeSummary, error)
	SetBadgePicture(ctx interface{}, cohort int, name, imageUrl string) (int64, error)
	GrantCareEnergy(ctx interface{}, userID primitive.ObjectID, amount int, note, grantedBy string) error
	UseCareEnergyProtect(ctx interface{}, userID primitive.ObjectID, dateStr string) error
	UseCareEnergyFeed(ctx interface{}, userID primitive.ObjectID, quantity, points int) error
	UseCareEnergyCharacter(ctx interface{}, userID primitive.ObjectID, effect string) error
	GiftCareEnergy(ctx interface{}, giverID, recipientID primitive.ObjectID, quantity, points int, note string) error
	RescueCareEnergy(ctx interface{}, giverID, recipientID primitive.ObjectID, dateStr, note string) error
	UpdateReflectionFeedback(ctx interface{}, userID, reflectionID primitive.ObjectID, feedback string, author FeedbackAuthor) error
	CreateReflection(ctx interface{}, userID primitive.ObjectID, reflection Reflection) error
	EditOwnReflection(ctx interface{}, userID, reflectionID primitive.ObjectID, content ReflectionContent) error
	AddProfileComment(ctx interface{}, userID primitive.ObjectID, comment ProfileComment) error
	DeleteProfileComment(ctx interface{}, userID primitive.ObjectID, commentID primitive.ObjectID) error
	AddProfileReaction(ctx interface{}, userID primitive.ObjectID, reaction Reaction) error
	AddPlantReaction(ctx interface{}, userID primitive.ObjectID, reaction Reaction) error
	GrantCosmetic(ctx interface{}, userID primitive.ObjectID, cosmeticID string) (bool, error)
	RevokeCosmetic(ctx interface{}, userID primitive.ObjectID, cosmeticID, slot, legacyValue string) (bool, error)
	EquipCosmetic(ctx interface{}, userID primitive.ObjectID, cosmeticID, slot string, requiresOwnership bool) error
	UnequipCosmetic(ctx interface{}, userID primitive.ObjectID, slot string) error
	FindCohortLearnersWithReflections(ctx interface{}, cohort int, fields bson.M, n int, textDay string) ([]User, error)
	FindByIDWithFields(ctx interface{}, id primitive.ObjectID, projection bson.M) (*User, error)
}

// Avatar is a DiceBear avatar: Options[style][part] = value, or nil for "None".
type Avatar struct {
	Style   string                        `bson:"style" json:"style"`
	Seed    string                        `bson:"seed" json:"seed"`
	Bg      string                        `bson:"bg" json:"bg"`
	Options map[string]map[string]*string `bson:"options,omitempty" json:"options,omitempty"`
}
