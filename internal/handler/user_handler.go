package handler

import (
	"encoding/json"
	"context"
	"errors"
	"gofiber-baro/internal/service/staff"
	"html"
	"log"
	"strings"
	"time"

	"gofiber-baro/internal/domain"
	"gofiber-baro/internal/service/achievement"
	"gofiber-baro/internal/service/attendance"
	"gofiber-baro/internal/service/milestone"
	"gofiber-baro/internal/service/user"
	middleware "gofiber-baro/pkg/middleware"
	"gofiber-baro/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type UserHandler struct {
	userService       *user.Service
	careEnergyService *user.CareEnergyService
	milestones        milestoneReconciler
	achievements      achievementReconciler
	db                interface{}
	progress          *attendance.ProgressService
}

type milestoneReconciler interface {
	Reconcile(ctx context.Context, userID primitive.ObjectID, now time.Time) ([]domain.TeacherGiftBox, error)
}

type achievementReconciler interface {
	Reconcile(ctx context.Context, userID primitive.ObjectID, now time.Time) ([]domain.TeacherGiftBox, error)
	RecordSocial(ctx context.Context, userID primitive.ObjectID, event string, now time.Time) (*domain.TeacherGiftBox, error)
}

// ponytail: mirrors the PALETTES name list in react-genbaro/src/lib/plant-variants.ts — keep in sync
var validPlantPalettes = map[string]bool{
	"Forest": true, "Sunset": true, "Ocean": true, "Desert": true, "Rose": true,
	"Lavender": true, "Sunshine": true, "Mint": true, "Coral": true, "Autumn": true,
	"Jade": true, "Berry": true, "Citrus": true, "Slate": true, "Blush": true, "Midnight": true,
}

// ponytail: mirrors the PlantSpecies union in react-genbaro/src/lib/plant-variants.ts — keep in sync
var validPlantSpecies = map[string]bool{
	"flower": true, "cactus": true, "succulent": true, "tree": true, "fern": true,
	"vine": true, "bamboo": true, "palm": true, "mushroom": true, "pine": true,
	"clover": true, "orchid": true, "coral": true, "grass": true, "lotus": true,
	"bonsai": true, "flytrap": true, "sunflower": true, "topiary": true,
	"strawberry": true, "tulip": true, "pumpkin-vine": true,
}

// ponytail: mirrors POT_STYLES/LEAF_STYLES/FLOWER_TYPES/STEM_STYLES in plant-variants.ts — keep in sync
var validPlantPots = map[string]bool{
	"round": true, "square": true, "tall": true, "bowl": true,
	// admin-only reward pots — see SPECIAL_POT_STYLES in plant-variants.ts
	"trophy": true, "starlight": true, "rainbow": true, "crystal": true, "sweetheart": true,
	"laurel": true, "constellation": true, "mosaic": true, "royal": true, "firework": true,
}
var validPlantLeaves = map[string]bool{"rounded": true, "pointed": true, "wide": true}
var validPlantFlowers = map[string]bool{"daisy": true, "tulip": true, "star": true}
var validPlantStems = map[string]bool{"straight": true, "curved": true, "leaning": true}

// userListFields drops what no list screen reads; the classmate panel loads a learner's
// recommendations from GET /users/:id when opened.
var userListFields = bson.M{
	"reflections": 0, "password": 0, "profile_comments": 0, "profile_reactions": 0, "plant_reactions": 0,
	"care_energy_log": 0, "fertilizer_log": 0, "gift_boxes": 0, "owned_cosmetic_ids": 0, "new_cosmetic_ids": 0,
}

func NewUserHandler(userService *user.Service, careEnergyService *user.CareEnergyService, milestones *milestone.Service, achievements *achievement.Service, progress *attendance.ProgressService) *UserHandler {
	return &UserHandler{userService: userService, careEnergyService: careEnergyService, milestones: milestones, achievements: achievements, progress: progress}
}

func (h *UserHandler) LoginUser(c *fiber.Ctx) error {
	var loginData struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := c.BodyParser(&loginData); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if loginData.Email == "" || loginData.Password == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "Email and password are required")
	}

	token, role, userId, mustChange, err := h.authenticateUser(loginData.Email, loginData.Password)
	if err != nil {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid credentials")
	}
	middleware.SetSession(c, token)

	return utils.SendResponse(c, fiber.StatusOK, "Login successful", map[string]interface{}{
		"token":                token,
		"role":                 role,
		"userId":               userId,
		"must_change_password": mustChange,
	})
}

func (h *UserHandler) VerifyToken(c *fiber.Ctx) error {
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	// Refresh the cookie; for a session from before cookies, this is where it moves into one.
	if t, ok := c.Locals("token").(string); ok && t != "" {
		middleware.SetSession(c, t)
	}
	mustChange := false
	if u, err := h.userService.GetUserByIDWithFields(claims.UserID, bson.M{"must_change_password": 1}); err == nil && u != nil {
		mustChange = u.MustChangePassword
	}
	return utils.SendResponse(c, fiber.StatusOK, "Token is valid", fiber.Map{
		"role":                 claims.Role,
		"userId":               claims.UserID,
		"must_change_password": mustChange,
	})
}

func (h *UserHandler) CreateReflection(c *fiber.Ctx) error {
	userID := c.Params("id")
	objectID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	if claims.Role != "admin" && claims.UserID != userID {
		return utils.SendError(c, fiber.StatusForbidden, "You are not allowed to post reflection for this user")
	}

	var reflection domain.Reflection
	if err := c.BodyParser(&reflection); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid reflection data")
	}

	// Barometer Validation & Sanitization
	validZones := map[string]bool{
		"Comfort Zone":                           true,
		"Stretch Zone - Enjoying the Challenges": true,
		"Stretch Zone - Overwhelmed":             true,
		"Panic Zone":                             true,
		// Also allow lowercase variations as seen in the codebase
		"Stretch zone - Enjoying the challenges": true,
		"Stretch zone - Overwhelmed":             true,
	}

	if !validZones[reflection.ReflectionData.Barometer] {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid Barometer zone selected. Please choose from the provided options.")
	}

	if !reflectionAnswersComplete(reflection.ReflectionData) {
		return utils.SendError(c, fiber.StatusBadRequest, "Please answer all four questions before sending your reflection.")
	}

	// Sanitize all text inputs to prevent XSS
	reflection.ReflectionData.Barometer = html.EscapeString(reflection.ReflectionData.Barometer)

	for i, s := range reflection.ReflectionData.TechSessions.SessionName {
		reflection.ReflectionData.TechSessions.SessionName[i] = html.EscapeString(s)
	}
	reflection.ReflectionData.TechSessions.Happy = html.EscapeString(reflection.ReflectionData.TechSessions.Happy)
	reflection.ReflectionData.TechSessions.Improve = html.EscapeString(reflection.ReflectionData.TechSessions.Improve)

	for i, s := range reflection.ReflectionData.NonTechSessions.SessionName {
		reflection.ReflectionData.NonTechSessions.SessionName[i] = html.EscapeString(s)
	}
	reflection.ReflectionData.NonTechSessions.Happy = html.EscapeString(reflection.ReflectionData.NonTechSessions.Happy)
	reflection.ReflectionData.NonTechSessions.Improve = html.EscapeString(reflection.ReflectionData.NonTechSessions.Improve)

	reflection.UserID = objectID
	if reflection.Date.IsZero() {
		reflection.Date = utils.GetThailandTime()
	}
	reflection.Day = utils.GetThailandDate()

	createdReflection, err := h.createReflection(objectID, reflection)
	if err != nil {
		if err.Error() == "user has already created a reflection today" {
			return utils.SendError(c, fiber.StatusConflict, "You have already submitted a reflection today. Please try again tomorrow.")
		}
		log.Printf("CreateReflection error for user %s: %v", objectID.Hex(), err)
		return utils.SendError(c, fiber.StatusInternalServerError, "Error creating reflection")
	}
	h.attachMilestoneRewards(c.UserContext(), objectID, createdReflection)

	return utils.SendResponse(c, fiber.StatusCreated, "Reflection successfully created", createdReflection)
}

func (h *UserHandler) ReconcileReflectionMilestones(c *fiber.Ctx) error {
	userID := c.Params("id")
	objectID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}
	if claims.Role != "admin" && claims.UserID != userID {
		return utils.SendError(c, fiber.StatusForbidden, "You are not allowed to reconcile rewards for this user")
	}
	boxes, err := h.milestones.Reconcile(c.UserContext(), objectID, utils.GetThailandTime())
	if h.achievements != nil {
		achievementBoxes, achievementErr := h.achievements.Reconcile(c.UserContext(), objectID, utils.GetThailandTime())
		boxes = append(boxes, achievementBoxes...)
		if err == nil {
			err = achievementErr
		}
	}
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Reward reconciliation can be retried")
	}
	return utils.SendResponse(c, fiber.StatusOK, "Reflection rewards reconciled", boxes)
}

func (h *UserHandler) attachMilestoneRewards(ctx context.Context, userID primitive.ObjectID, reflection *domain.Reflection) {
	if h.milestones == nil || reflection == nil {
		return
	}
	boxes, err := h.milestones.Reconcile(ctx, userID, utils.GetThailandTime())
	reflection.RewardBoxes = boxes
	if h.achievements != nil {
		achievementBoxes, achievementErr := h.achievements.Reconcile(ctx, userID, utils.GetThailandTime())
		reflection.RewardBoxes = append(reflection.RewardBoxes, achievementBoxes...)
		if err == nil {
			err = achievementErr
		}
	}
	if err != nil {
		log.Printf("milestone reconciliation error for user %s: %v", userID.Hex(), err)
		reflection.RewardWarning = "Your reflection was saved. Your reward will be checked again shortly."
	}
}

func (h *UserHandler) recordSocialAchievement(ctx context.Context, userID primitive.ObjectID, event string) {
	if h.achievements == nil {
		return
	}
	if _, err := h.achievements.RecordSocial(ctx, userID, event, utils.GetThailandTime()); err != nil {
		log.Printf("social achievement error for user %s: %v", userID.Hex(), err)
	}
}

func (h *UserHandler) GetUserReflections(c *fiber.Ctx) error {
	userID := c.Params("id")
	objectID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	if claims.Role != "admin" && claims.UserID != userID {
		return utils.SendError(c, fiber.StatusForbidden, "You are not allowed to access this user's reflections")
	}

	reflections, err := h.getReflections(objectID)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error retrieving reflections")
	}

	return utils.SendResponse(c, fiber.StatusOK, "User reflections retrieved", reflections)
}

func (h *UserHandler) GetCohort(c *fiber.Ctx) error {
	cohort := c.Params("cohort")
	if cohort == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "Cohort is required")
	}

	users, _, err := h.userService.GetAllUsers(0, "", "", "", "first_name", 1, 1, 500)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error fetching cohort")
	}

	return utils.SendResponse(c, fiber.StatusOK, "Cohort retrieved", users)
}

func (h *UserHandler) GetUserByID(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "User ID is required")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	var user *domain.User
	var err error
	if claims.Role == "admin" {
		user, err = h.userService.GetUserByID(id)
	} else {
		user, err = h.userService.GetUserByIDWithFields(id, bson.M{"reflections": 0, "password": 0})
	}
	if err != nil {
		return utils.SendError(c, fiber.StatusNotFound, "User not found")
	}

	isAdmin := claims.Role == "admin"

	// Admin sees everything, user sees their own profile with limited data
	if isAdmin {
		user.Password = ""
		return utils.SendResponse(c, fiber.StatusOK, "User retrieved", user)
	}

	// Non-admin: can only see users from their own cohort
	if user.CohortNumber != claims.Cohort {
		return utils.SendError(c, fiber.StatusForbidden, "You can only view profiles within your own cohort")
	}

	// Return safe version without sensitive data
	return utils.SendResponse(c, fiber.StatusOK, "User retrieved", user.ToSafe())
}

func (h *UserHandler) GetUserProfile(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return utils.SendError(c, fiber.StatusUnauthorized, "Unauthorized")
	}

	user, err := h.userService.GetUserByID(userID.(string))
	if err != nil {
		return utils.SendError(c, fiber.StatusNotFound, "User not found")
	}

	user.Password = ""

	return utils.SendResponse(c, fiber.StatusOK, "User profile retrieved", user)
}

func (h *UserHandler) UpdateUser(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "User ID is required")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	// Security: ONLY admins can use the general update endpoint
	if claims.Role != "admin" {
		return utils.SendError(c, fiber.StatusForbidden, "Only admins can update general user information. Learners should use the personal-details endpoint.")
	}

	// The JWT only says "admin"; ask the database what this person may do now.
	caller, cerr := h.userService.GetUserByID(claims.UserID)
	if cerr != nil || !mayEditUsers(caller) {
		return utils.SendError(c, fiber.StatusForbidden, "Your role can't edit users")
	}

	var body map[string]interface{}
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}
	body, ok = cleanUserUpdate(body)
	if !ok {
		return utils.SendError(c, fiber.StatusBadRequest, "Roles, team access and passwords are not changed here")
	}
	target, terr := h.userService.GetUserByID(id)
	if terr != nil || target == nil {
		return utils.SendError(c, fiber.StatusNotFound, "User not found")
	}
	if !mayEditTarget(caller, target) {
		return utils.SendError(c, fiber.StatusForbidden, "Only the owner can edit staff accounts")
	}

	if err := h.userService.UpdateUser(id, body); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error updating user")
	}

	return utils.SendResponse(c, fiber.StatusOK, "User updated successfully", nil)
}

func (h *UserHandler) UseCareEnergyProtect(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "User ID is required")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	if claims.UserID != id {
		return utils.SendError(c, fiber.StatusForbidden, "You can only use your own Care Energy")
	}

	var body struct {
		Date string `json:"date"`
	}
	if err := c.BodyParser(&body); err != nil || body.Date == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "A date is required")
	}

	userID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	if err := h.careEnergyService.ProtectDate(userID, body.Date); err != nil {
		switch {
		case errors.Is(err, user.ErrInvalidProtectDate):
			return utils.SendError(c, fiber.StatusBadRequest, "That date can't be protected")
		case errors.Is(err, domain.ErrDateAlreadyProtected):
			return utils.SendError(c, fiber.StatusConflict, "That date is already protected")
		case errors.Is(err, domain.ErrInsufficientCareEnergy):
			return utils.SendError(c, fiber.StatusConflict, "Not enough Care Energy")
		default:
			return utils.SendError(c, fiber.StatusInternalServerError, "Error using Care Energy")
		}
	}

	return utils.SendResponse(c, fiber.StatusOK, "Streak protected", nil)
}

func (h *UserHandler) UseCareEnergyFeed(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "User ID is required")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	if claims.UserID != id {
		return utils.SendError(c, fiber.StatusForbidden, "You can only use your own Care Energy")
	}

	userID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	var body struct {
		Quantity int `json:"quantity"`
	}
	_ = c.BodyParser(&body)
	if body.Quantity < 1 {
		body.Quantity = 1
	}

	if err := h.careEnergyService.Feed(userID, body.Quantity); err != nil {
		switch {
		case errors.Is(err, user.ErrInvalidFeedQuantity):
			return utils.SendError(c, fiber.StatusBadRequest, "Quantity must be at least 1")
		case errors.Is(err, domain.ErrInsufficientCareEnergy):
			return utils.SendError(c, fiber.StatusConflict, "Not enough Care Energy")
		default:
			return utils.SendError(c, fiber.StatusInternalServerError, "Error using Care Energy")
		}
	}

	return utils.SendResponse(c, fiber.StatusOK, "Plant fed", nil)
}

func (h *UserHandler) GetCareEnergy(c *fiber.Ctx) error {
	id := c.Params("id")
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}
	if claims.UserID != id && claims.Role != "admin" {
		return utils.SendError(c, fiber.StatusForbidden, "You can only view your own Care Energy")
	}
	userID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}
	state, err := h.careEnergyService.CareEnergyState(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusNotFound, "User not found")
	}
	return utils.SendResponse(c, fiber.StatusOK, "Care Energy retrieved", state)
}

func (h *UserHandler) CareForCharacter(c *fiber.Ctx) error {
	id := c.Params("id")
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}
	if claims.UserID != id {
		return utils.SendError(c, fiber.StatusForbidden, "You can only care for your own character")
	}
	userID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}
	result, err := h.careEnergyService.CareCharacter(userID)
	if errors.Is(err, domain.ErrInsufficientCareEnergy) {
		return utils.SendError(c, fiber.StatusConflict, "Not enough Care Energy")
	}
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Could not care for character")
	}
	return utils.SendResponse(c, fiber.StatusOK, "Your character enjoyed that", result)
}

// resolveGenmate validates the caller and the :id target, and enforces that a
// non-admin caller shares the target's cohort. On failure it writes the
// error response and returns a nil target - callers must check target, not the
// error, since utils.SendError returns nil when the write succeeds.
func (h *UserHandler) resolveGenmate(c *fiber.Ctx) (primitive.ObjectID, primitive.ObjectID, *domain.User, error) {
	var giverOID, recipientOID primitive.ObjectID

	recipientID := c.Params("id")
	if recipientID == "" {
		return giverOID, recipientOID, nil, utils.SendError(c, fiber.StatusBadRequest, "User ID is required")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return giverOID, recipientOID, nil, utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	giverOID, err := primitive.ObjectIDFromHex(claims.UserID)
	if err != nil {
		return giverOID, recipientOID, nil, utils.SendError(c, fiber.StatusBadRequest, "Invalid giver ID")
	}

	recipientOID, err = primitive.ObjectIDFromHex(recipientID)
	if err != nil {
		return giverOID, recipientOID, nil, utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	target, err := h.userService.GetUserByID(recipientID)
	if err != nil {
		return giverOID, recipientOID, nil, utils.SendError(c, fiber.StatusNotFound, "User not found")
	}

	if claims.Role != "admin" && claims.Cohort != target.CohortNumber {
		return giverOID, recipientOID, nil, utils.SendError(c, fiber.StatusForbidden, "You can only do that for someone in your cohort")
	}

	return giverOID, recipientOID, target, nil
}

func (h *UserHandler) GiftCareEnergy(c *fiber.Ctx) error {
	giverOID, recipientOID, target, resp := h.resolveGenmate(c)
	if target == nil {
		return resp
	}

	var body struct {
		Quantity int `json:"quantity"`
	}
	_ = c.BodyParser(&body)
	if body.Quantity < 1 {
		body.Quantity = 1
	}

	note := strings.TrimSpace("Fertilized " + target.FirstName + " " + target.LastName)

	if err := h.careEnergyService.Gift(giverOID, recipientOID, body.Quantity, note); err != nil {
		switch {
		case errors.Is(err, user.ErrInvalidFeedQuantity):
			return utils.SendError(c, fiber.StatusBadRequest, "Quantity must be at least 1")
		case errors.Is(err, user.ErrCannotGiftSelf):
			return utils.SendError(c, fiber.StatusBadRequest, "Use Feed to fertilize your own plant")
		case errors.Is(err, domain.ErrInsufficientCareEnergy):
			return utils.SendError(c, fiber.StatusConflict, "Not enough Care Energy")
		default:
			return utils.SendError(c, fiber.StatusInternalServerError, "Error sending Care Energy")
		}
	}

	h.recordSocialAchievement(c.UserContext(), giverOID, "care-energy-gift")
	return utils.SendResponse(c, fiber.StatusOK, "Care Energy sent", nil)
}

func (h *UserHandler) RescueCareEnergy(c *fiber.Ctx) error {
	giverOID, recipientOID, target, resp := h.resolveGenmate(c)
	if target == nil {
		return resp
	}

	var body struct {
		Date string `json:"date"`
	}
	if err := c.BodyParser(&body); err != nil || body.Date == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "A date is required")
	}

	note := strings.TrimSpace("Rescued " + target.FirstName + " " + target.LastName)

	if err := h.careEnergyService.Rescue(giverOID, recipientOID, body.Date, note); err != nil {
		switch {
		case errors.Is(err, user.ErrInvalidProtectDate):
			return utils.SendError(c, fiber.StatusBadRequest, "That date can't be protected")
		case errors.Is(err, user.ErrCannotGiftSelf):
			return utils.SendError(c, fiber.StatusBadRequest, "Use Protect to cover your own missed day")
		case errors.Is(err, domain.ErrDateAlreadyProtected):
			return utils.SendError(c, fiber.StatusConflict, "That day is already protected")
		case errors.Is(err, domain.ErrInsufficientCareEnergy):
			return utils.SendError(c, fiber.StatusConflict, "Not enough Care Energy")
		default:
			return utils.SendError(c, fiber.StatusInternalServerError, "Error rescuing that day")
		}
	}

	h.recordSocialAchievement(c.UserContext(), giverOID, "streak-rescue")
	return utils.SendResponse(c, fiber.StatusOK, "Day rescued", nil)
}

func (h *UserHandler) UpdatePersonalDetails(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "User ID is required")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	// Security: Only allow user to update their own details
	if claims.UserID != id {
		return utils.SendError(c, fiber.StatusForbidden, "You can only update your own details")
	}

	update, msg := personalDetailsUpdate(c.Body())
	if msg != "" {
		return utils.SendError(c, fiber.StatusBadRequest, msg)
	}

	if err := h.userService.UpdateUser(id, update); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error updating personal details")
	}

	return utils.SendResponse(c, fiber.StatusOK, "Personal details updated successfully", nil)
}

func (h *UserHandler) AwardBadge(c *fiber.Ctx) error {
	type RequestBody struct {
		UserID   string `json:"user_id"`
		Type     string `json:"type"`
		Name     string `json:"name"`
		Emoji    string `json:"emoji"`
		ImageUrl string `json:"imageUrl"`
		Color    string `json:"color"`
		Style    string `json:"style"`
	}

	var body RequestBody
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if body.UserID == "" || body.Name == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "User ID and badge name are required")
	}

	userID, err := primitive.ObjectIDFromHex(body.UserID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	if err := h.userService.AwardBadge(userID, body.Type, body.Name, body.Emoji, body.ImageUrl, body.Color, body.Style); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error awarding badge")
	}

	return utils.SendResponse(c, fiber.StatusOK, "Badge awarded successfully", nil)
}

func (h *UserHandler) GetGenmateGarden(c *fiber.Ctx) error {
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	if claims.Cohort <= 0 {
		return utils.SendResponse(c, fiber.StatusOK, "Genmate garden retrieved", fiber.Map{
			"users": []interface{}{},
		})
	}

	me, err := h.userService.GetUserByID(claims.UserID)
	if err != nil || me.GenmateGroup == "" {
		return utils.SendResponse(c, fiber.StatusOK, "Genmate garden retrieved", fiber.Map{
			"users": []interface{}{},
		})
	}

	users, _, err := h.userService.GetAllUsers(claims.Cohort, "learner", "", "", "first_name", 1, 1, 1000)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error fetching genmate garden")
	}

	members := make([]fiber.Map, 0)
	for _, u := range users {
		if u.Deleted || u.GenmateGroup != me.GenmateGroup {
			continue
		}

		dates := make([]string, 0, len(u.Reflections))
		for _, r := range u.Reflections {
			day := r.Day
			if day == "" {
				day = r.Date.Format(time.RFC3339)
			}
			dates = append(dates, day)
		}

		protectedDates := make([]string, 0)
		for _, entry := range u.CareEnergyLog {
			if entry.Kind == "protect" && entry.RelatedDate != "" {
				protectedDates = append(protectedDates, entry.RelatedDate)
			}
		}

		members = append(members, fiber.Map{
			"_id":                u.ID.Hex(),
			"first_name":         u.FirstName,
			"last_name":          u.LastName,
			"cohort_number":      u.CohortNumber,
			"genmate_group":      u.GenmateGroup,
			"reflection_dates":   dates,
			"growth_points":      u.GrowthPoints,
			"protected_dates":    protectedDates,
			"plant_reactions":    u.PlantReactions,
			"selected_palette":   u.SelectedPalette,
			"selected_species":   u.SelectedSpecies,
			"selected_pot":       u.SelectedPot,
			"selected_leaf":      u.SelectedLeaf,
			"selected_flower":    u.SelectedFlower,
			"selected_stem":      u.SelectedStem,
			"equipped_cosmetics": u.EquippedCosmetics,
		})
	}

	return utils.SendResponse(c, fiber.StatusOK, "Genmate garden retrieved", fiber.Map{
		"users": members,
	})
}

// enforceCohortAccess mirrors StampHandler's guard of the same name
// (internal/handler/stamp_handler.go) verbatim by behavior: a learner may
// only read their own cohort (re-checked against fresh DB state, not the
// possibly-stale JWT claim), admins bypass entirely. Not shared as a single
// function across handlers to avoid a cross-handler dependency for ~10 lines
// of logic — see COHORT_FARM_SPEC.md, ticket 07.
func (h *UserHandler) enforceCohortAccess(c *fiber.Ctx, cohort int) error {
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}
	if claims.Role == "admin" {
		return nil
	}
	me, err := h.userService.GetUserByID(claims.UserID)
	if err != nil {
		return utils.SendError(c, fiber.StatusUnauthorized, "User data not found")
	}
	if cohort != me.CohortNumber {
		return utils.SendError(c, fiber.StatusForbidden, "You cannot access other cohorts")
	}
	return nil
}

// GetCohortGarden returns every learner in the cohort, grouped by
// genmate_group, for the cohort-wide memory farm (COHORT_FARM_SPEC.md).
// Learners with no group land in one "Unaffiliated" bucket rather than being
// silently dropped — ticket 06's decision: a permanent memory shouldn't erase
// anyone the way the 2D admin garden's live view reasonably does.
func (h *UserHandler) GetCohortGarden(c *fiber.Ctx) error {
	cohort, err := c.ParamsInt("cohortNumber", 0)
	if err != nil || cohort <= 0 {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid cohort")
	}

	if err := h.enforceCohortAccess(c, cohort); err != nil {
		return err
	}

	users, _, err := h.userService.GetAllUsers(cohort, "learner", "", "", "first_name", 1, 1, 1000)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error fetching cohort garden")
	}

	const unaffiliatedGroupName = "Unaffiliated"
	groupOrder := make([]string, 0)
	groupMembers := make(map[string][]fiber.Map)

	for _, u := range users {
		if u.Deleted {
			continue
		}

		groupName := u.GenmateGroup
		if groupName == "" {
			groupName = unaffiliatedGroupName
		}
		if _, seen := groupMembers[groupName]; !seen {
			groupOrder = append(groupOrder, groupName)
		}

		dates := make([]string, 0, len(u.Reflections))
		for _, r := range u.Reflections {
			day := r.Day
			if day == "" {
				day = r.Date.Format(time.RFC3339)
			}
			dates = append(dates, day)
		}

		protectedDates := make([]string, 0)
		for _, entry := range u.CareEnergyLog {
			if entry.Kind == "protect" && entry.RelatedDate != "" {
				protectedDates = append(protectedDates, entry.RelatedDate)
			}
		}

		groupMembers[groupName] = append(groupMembers[groupName], fiber.Map{
			"_id":                u.ID.Hex(),
			"first_name":         u.FirstName,
			"last_name":          u.LastName,
			"cohort_number":      u.CohortNumber,
			"genmate_group":      groupName,
			"reflection_dates":   dates,
			"growth_points":      u.GrowthPoints,
			"protected_dates":    protectedDates,
			"plant_reactions":    u.PlantReactions,
			"selected_palette":   u.SelectedPalette,
			"selected_species":   u.SelectedSpecies,
			"selected_pot":       u.SelectedPot,
			"selected_leaf":      u.SelectedLeaf,
			"selected_flower":    u.SelectedFlower,
			"selected_stem":      u.SelectedStem,
			"equipped_cosmetics": u.EquippedCosmetics,
		})
	}

	groups := make([]fiber.Map, 0, len(groupOrder))
	for _, name := range groupOrder {
		groups = append(groups, fiber.Map{
			"group_name": name,
			"members":    groupMembers[name],
		})
	}

	return utils.SendResponse(c, fiber.StatusOK, "Cohort garden retrieved", fiber.Map{
		"groups": groups,
	})
}

func (h *UserHandler) GetAllUsers(c *fiber.Ctx) error {
	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	cohort := c.QueryInt("cohort", 0)
	if claims.Role != "admin" {
		// Enforce cohort restriction for learners: ignore any cohort query param and use their own
		cohort = claims.Cohort

		// Defensive: prevent returning all users if cohort is 0 or invalid
		if cohort <= 0 {
			return utils.SendResponse(c, fiber.StatusOK, "Users retrieved", fiber.Map{
				"users": []interface{}{},
				"total": 0,
				"page":  1,
				"limit": 50,
			})
		}
	}

	role := c.Query("role", "")
	email := c.Query("email", "")
	search := c.Query("search", "")
	sort := c.Query("sort", "first_name")
	sortDir := c.QueryInt("sortDir", 1)
	page := c.QueryInt("page", 1)
	limit := c.QueryInt("limit", 50)

	users, total, err := h.userService.GetUsersWithFields(userListFields, cohort, role, email, search, sort, sortDir, page, limit)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error fetching users")
	}

	isAdmin := claims.Role == "admin"

	if isAdmin {
		for i := range users {
			users[i].Password = ""
		}
		return utils.SendResponse(c, fiber.StatusOK, "Users retrieved", fiber.Map{
			"users": users,
			"total": total,
			"page":  page,
			"limit": limit,
		})
	}

	safeUsers := make([]domain.UserSafe, len(users))
	for i, user := range users {
		safeUsers[i] = user.ToSafe()
	}

	return utils.SendResponse(c, fiber.StatusOK, "Users retrieved", fiber.Map{
		"users": safeUsers,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (h *UserHandler) AddProfileComment(c *fiber.Ctx) error {
	userID := c.Params("id")
	targetOID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	commenterOID, err := primitive.ObjectIDFromHex(claims.UserID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid commenter ID")
	}

	var body struct {
		Content  string `json:"content"`
		ParentID string `json:"parentId,omitempty"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if body.Content == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "Content is required")
	}

	// Fetch commenter's actual data to prevent impersonation
	commenter, err := h.userService.GetUserByID(claims.UserID)
	if err != nil {
		return utils.SendError(c, fiber.StatusNotFound, "Commenter user not found")
	}

	if err := h.userService.AddProfileComment(targetOID, commenterOID, commenter.ZoomName, commenter.CohortNumber, body.Content, body.ParentID); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error adding comment")
	}

	return utils.SendResponse(c, fiber.StatusCreated, "Comment added successfully", nil)
}

func (h *UserHandler) DeleteProfileComment(c *fiber.Ctx) error {
	userID := c.Params("id")
	commentID := c.Params("commentId")

	targetOID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	commentOID, err := primitive.ObjectIDFromHex(commentID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid comment ID")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	// Security: Only admin can delete any comment, or user can delete comment on their own profile?
	// Usually admin only for moderation, or the user who wrote the comment.
	// But the user specifically asked for admin UI.
	if claims.Role != "admin" {
		return utils.SendError(c, fiber.StatusForbidden, "Only admins can delete profile comments")
	}

	if err := h.userService.DeleteProfileComment(targetOID, commentOID); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error deleting profile comment")
	}

	return utils.SendResponse(c, fiber.StatusOK, "Comment deleted successfully", nil)
}

func (h *UserHandler) AddProfileReaction(c *fiber.Ctx) error {
	userID := c.Params("id")
	targetOID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	reactorOID, err := primitive.ObjectIDFromHex(claims.UserID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid reactor ID")
	}

	var body struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if body.Value == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "Reaction value is required")
	}

	if body.Type == "" {
		body.Type = "emoji"
	}

	if err := h.userService.AddProfileReaction(targetOID, reactorOID, body.Type, body.Value); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error adding reaction")
	}

	if targetOID != reactorOID {
		h.recordSocialAchievement(c.UserContext(), reactorOID, "profile-reaction")
	}
	return utils.SendResponse(c, fiber.StatusCreated, "Reaction added successfully", nil)
}

func (h *UserHandler) AddPlantReaction(c *fiber.Ctx) error {
	userID := c.Params("id")
	targetOID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}

	claims, ok := c.Locals("user").(*middleware.Claims)
	if !ok {
		return utils.SendError(c, fiber.StatusUnauthorized, "Invalid token claims")
	}

	reactorOID, err := primitive.ObjectIDFromHex(claims.UserID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid reactor ID")
	}

	if claims.Role != "admin" {
		me, err := h.userService.GetUserByID(claims.UserID)
		if err != nil {
			return utils.SendError(c, fiber.StatusForbidden, "You can only cheer your genmates' plants")
		}
		target, err := h.userService.GetUserByID(userID)
		if err != nil {
			return utils.SendError(c, fiber.StatusNotFound, "User not found")
		}
		if me.GenmateGroup == "" || me.GenmateGroup != target.GenmateGroup {
			return utils.SendError(c, fiber.StatusForbidden, "You can only cheer your genmates' plants")
		}
	}

	var body struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if body.Value == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "Reaction value is required")
	}

	if body.Type == "" {
		body.Type = "emoji"
	}

	if err := h.userService.AddPlantReaction(targetOID, reactorOID, body.Type, body.Value); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error adding reaction")
	}

	if targetOID != reactorOID {
		h.recordSocialAchievement(c.UserContext(), reactorOID, "garden-cheer")
	}
	return utils.SendResponse(c, fiber.StatusCreated, "Reaction added successfully", nil)
}

func (h *UserHandler) GetDomainUserByID(id string) (*domain.User, error) {
	return h.userService.GetUserByID(id)
}

// mayEditUsers: only an Owner or Admin may use the general user update.
func mayEditUsers(u *domain.User) bool {
	if u == nil {
		return false
	}
	return staff.Can(staff.Effective(u.Role, u.StaffRole), staff.CapCohortAdmin)
}

// mayEditTarget keeps staff accounts (email included) out of reach of everyone but the owner.
func mayEditTarget(caller, target *domain.User) bool {
	if caller == nil || target == nil {
		return false
	}
	if target.Role == "admin" {
		return staff.Effective(caller.Role, caller.StaffRole) == staff.Owner
	}
	return true
}

// cleanUserUpdate refuses an update that touches role or team fields (or the id) and an empty one.
func cleanUserUpdate(body map[string]interface{}) (map[string]interface{}, bool) {
	if len(body) == 0 {
		return nil, false
	}
	for k := range body {
		switch strings.ToLower(k) {
		case "role", "staff_role", "staff_cohorts", "staff_groups", "_id", "id", "password", "must_change_password", "deleted":
			return nil, false
		}
	}
	return body, true
}

// canLogIn: right password, and not a removed team member.
func canLogIn(u *domain.User, password string) bool {
	return u.Role != "disabled" && utils.CheckPasswordHash(password, u.Password)
}

func (h *UserHandler) authenticateUser(email, password string) (string, string, string, bool, error) {
	user, err := h.userService.GetUserByEmail(email)
	if err != nil {
		return "", "", "", false, errors.New("invalid credentials")
	}

	if !canLogIn(user, password) {
		return "", "", "", false, errors.New("invalid credentials")
	}

	token, err := utils.GenerateJWT(user.ID, user.Role, user.CohortNumber, "")
	if err != nil {
		return "", "", "", false, errors.New("could not generate token")
	}

	return token, user.Role, user.ID.Hex(), user.MustChangePassword, nil
}

// EditMyReflection changes today's reflection while no TA has replied to it.
// @Summary  Edit my reflection  @Tags users  @Security BearerAuth  @Router /users/me/reflections/{reflectionId} [put]
func (h *UserHandler) EditMyReflection(c *fiber.Ctx) error {
	userID, ok := c.Locals("userID").(string)
	if !ok || userID == "" {
		return utils.SendError(c, fiber.StatusUnauthorized, "Unauthorized")
	}
	uid, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}
	rid, err := primitive.ObjectIDFromHex(c.Params("reflectionId"))
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid reflection ID")
	}
	var body domain.ReflectionContent
	if err := c.BodyParser(&body); err != nil || attendance.ZoneOf(body.Barometer) == "" {
		return utils.SendError(c, fiber.StatusBadRequest, "Pick a zone and fill in the reflection")
	}
	switch err := h.userService.EditReflection(uid, rid, body); {
	case err == nil:
		return utils.SendResponse(c, fiber.StatusOK, "Reflection updated", nil)
	case errors.Is(err, user.ErrReflectionNotFound):
		return utils.SendError(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, user.ErrReflectionNotToday), errors.Is(err, user.ErrReflectionReplied):
		return utils.SendError(c, fiber.StatusConflict, err.Error())
	default:
		return utils.SendError(c, fiber.StatusConflict, "This reflection can't be edited now")
	}
}

// ChangeMyPassword lets a signed-in user replace their password (and clears a reset's "must change").
// @Summary  Change my password  @Tags users  @Security BearerAuth  @Router /users/me/password [put]
func (h *UserHandler) ChangeMyPassword(c *fiber.Ctx) error {
	userID, ok := c.Locals("userID").(string)
	if !ok || userID == "" {
		return utils.SendError(c, fiber.StatusUnauthorized, "Unauthorized")
	}
	var body struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}
	u, err := h.userService.GetUserByID(userID)
	if err != nil || u == nil {
		return utils.SendError(c, fiber.StatusNotFound, "User not found")
	}
	if err := user.CheckNewPassword(u.Password, body.Current, body.Next); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, err.Error())
	}
	hash, err := utils.HashPassword(body.Next)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Could not save the password")
	}
	if err := h.userService.UpdateUser(userID, bson.M{"password": hash, "must_change_password": false}); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Could not save the password")
	}
	return utils.SendResponse(c, fiber.StatusOK, "Password changed", nil)
}

func (h *UserHandler) createReflection(userID primitive.ObjectID, reflection domain.Reflection) (*domain.Reflection, error) {
	return h.userService.CreateReflection(userID, reflection)
}

func (h *UserHandler) getReflections(userID primitive.ObjectID) ([]domain.Reflection, error) {
	return h.userService.GetReflections(userID)
}

// UpdateMyPreferences saves the caller's check-in style, random mode, avatar and skills.
// @Summary      Update my check-in style, avatar and skills
// @Tags         users
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "checkin_style, checkin_random, avatar, skills (all optional)"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      403  {object}  map[string]string  "locked: keep your streak going"
// @Security     BearerAuth
// @Router       /users/me/preferences [put]
func (h *UserHandler) UpdateMyPreferences(c *fiber.Ctx) error {
	userID, ok := c.Locals("userID").(string)
	if !ok || userID == "" {
		return utils.SendError(c, fiber.StatusUnauthorized, "Unauthorized")
	}
	oid, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid user ID")
	}
	var body struct {
		CheckinStyle  *string        `json:"checkin_style"`
		CheckinRandom *bool          `json:"checkin_random"`
		TourSeen      *bool          `json:"tour_seen"`
		JourneyQuote  *string        `json:"journey_quote"`
		Avatar        *domain.Avatar `json:"avatar"`
		Skills        *[]string      `json:"skills"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Invalid request body")
	}
	sum, err := h.progress.Summary(oid)
	if err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error loading your progress")
	}
	set := bson.M{}
	if body.CheckinStyle != nil {
		known, unlocked := user.StyleUnlocked(*body.CheckinStyle, sum.Streak, sum.PerfectWeek, sum.Champion)
		if !known {
			return utils.SendError(c, fiber.StatusBadRequest, "Unknown check-in style")
		}
		if !unlocked {
			return utils.SendError(c, fiber.StatusForbidden, "Locked: keep your streak going")
		}
		set["checkin_style"] = *body.CheckinStyle
	}
	if body.CheckinRandom != nil {
		set["checkin_random"] = *body.CheckinRandom
	}
	if body.TourSeen != nil && *body.TourSeen {
		set["tour_seen_at"] = time.Now()
	}
	if body.JourneyQuote != nil {
		if *body.JourneyQuote != "" && !primitive.IsValidObjectID(*body.JourneyQuote) {
			return utils.SendError(c, fiber.StatusBadRequest, "Invalid reflection")
		}
		set["journey_quote_id"] = *body.JourneyQuote
	}
	if body.Avatar != nil {
		if err := user.AvatarAllowed(*body.Avatar, sum.Streak); err != nil {
			if err == user.ErrAvatarLocked {
				return utils.SendError(c, fiber.StatusForbidden, "Locked: keep your streak going")
			}
			return utils.SendError(c, fiber.StatusBadRequest, err.Error())
		}
		set["avatar"] = body.Avatar
	}
	if body.Skills != nil {
		if len(*body.Skills) > 5 {
			return utils.SendError(c, fiber.StatusBadRequest, "You can add up to 5 skills")
		}
		for _, sk := range *body.Skills {
			if len([]rune(sk)) > 24 {
				return utils.SendError(c, fiber.StatusBadRequest, "Each skill can be at most 24 characters")
			}
		}
		set["skills"] = *body.Skills
	}
	if len(set) == 0 {
		return utils.SendError(c, fiber.StatusBadRequest, "Nothing to update")
	}
	if err := h.userService.UpdateUser(userID, set); err != nil {
		return utils.SendError(c, fiber.StatusInternalServerError, "Error saving preferences")
	}
	return utils.SendResponse(c, fiber.StatusOK, "Preferences updated", set)
}

// ponytail: trusts the client's own tier check (getPlantVariant/getUnlockedPalettes in
// plant-variants.ts) — only sanity-checks the palette name since it's a cosmetic,
// owner-only field. Port getEffectivePlantDays/TIER_THRESHOLDS to Go if this ladder
// ever gates something non-cosmetic.
func personalDetailsUpdate(raw []byte) (bson.M, string) {
	var body struct {
		Bio             *string             `json:"bio"`
		SocialLinks     *domain.SocialLinks `json:"social_links"`
		PinnedBadgeIDs  *[]string           `json:"pinned_badge_ids"`
		SelectedPalette *string             `json:"selected_palette"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, "Invalid request body"
	}
	update := bson.M{}
	if body.Bio != nil {
		if len(*body.Bio) > 1000 {
			return nil, "Bio must be under 1000 characters"
		}
		update["bio"] = *body.Bio
	}
	if l := body.SocialLinks; l != nil {
		for _, f := range []*string{&l.Instagram, &l.LinkedIn, &l.GitHub} {
			clean, ok := webLink(*f)
			if !ok {
				return nil, "Social links must be full web addresses starting with https://"
			}
			*f = clean
		}
		update["social_links"] = *l
	}
	if p := body.SelectedPalette; p != nil {
		if *p != "" && !validPlantPalettes[*p] {
			return nil, "Unknown palette"
		}
		update["selected_palette"] = *p
	}
	if body.PinnedBadgeIDs != nil {
		pinned := []primitive.ObjectID{}
		for _, pid := range *body.PinnedBadgeIDs {
			if oid, err := primitive.ObjectIDFromHex(pid); err == nil {
				pinned = append(pinned, oid)
			}
		}
		update["pinned_badge_ids"] = pinned
	}
	if len(update) == 0 {
		return nil, "Nothing to update"
	}
	return update, ""
}
