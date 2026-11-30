package main

import (
	"context"
	"time"

	"gofiber-baro/internal/service/calendar"
	"gofiber-baro/internal/service/report"
	"gofiber-baro/internal/service/slack"
	"gofiber-baro/internal/service/staff"
	"gofiber-baro/pkg/utils"
	"log"

	"gofiber-baro/internal/domain"
	"gofiber-baro/internal/handler"
	"gofiber-baro/internal/repository"
	"gofiber-baro/internal/service/achievement"
	"gofiber-baro/internal/service/attendance"
	"gofiber-baro/internal/service/character"
	"gofiber-baro/internal/service/chess"
	cohortService "gofiber-baro/internal/service/cohort"
	"gofiber-baro/internal/service/cup"
	"gofiber-baro/internal/service/giftbox"
	"gofiber-baro/internal/service/godevent"
	"gofiber-baro/internal/service/holiday"
	leaveService "gofiber-baro/internal/service/leave"
	"gofiber-baro/internal/service/milestone"
	notificationService "gofiber-baro/internal/service/notification"
	reflectionService "gofiber-baro/internal/service/reflection"
	"gofiber-baro/internal/service/reward"
	"gofiber-baro/internal/service/showcase"
	"gofiber-baro/internal/service/startupstory"
	userService "gofiber-baro/internal/service/user"
	"gofiber-baro/internal/storage"
	"gofiber-baro/pkg/middleware"

	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/mongo"
)

type Container struct {
	DB *mongo.Database

	UserRepo           domain.UserRepository
	AttendanceRepo     domain.AttendanceRepository
	LearnerStatsRepo   domain.LearnerStatsRepository
	StatsKeeper        *attendance.StatsKeeper
	AttendanceCodeRepo domain.AttendanceCodeRepository
	LeaveRepo          domain.LeaveRequestRepository
	HolidayRepo        domain.HolidayRepository
	TalkBoardRepo      domain.TalkBoardRepository
	NotificationRepo   domain.NotificationRepository
	CohortSettingsRepo domain.CohortSettingsRepository
	StampRepo          domain.StampRepository
	CohortRepo         domain.CohortRepository
	AuditLogRepo       domain.AuditLogRepository
	GiftBoxRepo        *repository.GiftBoxRepository
	CharacterRepo      *repository.BaroCharacterRepository
	ShowcaseRepo       *repository.ShowcaseRepository
	GodEventRepo       *repository.GodEventRepository
	StartupStoryRepo   *repository.StartupStoryRepository

	StampStorage storage.Storage

	UserService                 *userService.Service
	BadgeService                *userService.BadgeService
	CareEnergyService           *userService.CareEnergyService
	CosmeticService             *userService.CosmeticService
	ReflectionService           *reflectionService.Service
	BarometerService            *reflectionService.BarometerService
	LeaveService                *leaveService.Service
	HolidayService              *holiday.Service
	NotificationService         *notificationService.Service
	RewardService               *reward.Service
	GiftBoxService              *giftbox.Service
	CharacterService            *character.Service
	CharacterGrowthService      *character.GrowthService
	CharacterOwnershipService   *character.OwnershipService
	CharacterEggService         *character.EggService
	ShowcaseService             *showcase.Service
	GodEventService             *godevent.Service
	MilestoneService            *milestone.Service
	AchievementService          *achievement.Service
	AttendanceCodeService       *attendance.CodeService
	AttendanceSubmissionService *attendance.SubmissionService
	AttendanceStatsService      *attendance.StatsService
	AttendanceOverviewService   *attendance.OverviewService
	AttendanceExportService     *attendance.ExportService
	CohortService               *cohortService.Service
	CupRepo                     *repository.CupRepository
	CupService                  *cup.Service
	CheckinService              *attendance.CheckinService
	ProgressService             *attendance.ProgressService
	StartupStoryService         *startupstory.Service

	UserHandler         *handler.UserHandler
	AdminHandler        *handler.AdminHandler
	AttendanceHandler   *handler.AttendanceHandler
	LeaveHandler        *handler.LeaveHandler
	HolidayHandler      *handler.HolidayHandler
	TalkBoardHandler    *handler.TalkBoardHandler
	NotificationHandler *handler.NotificationHandler
	CohortHandler       *handler.CohortHandler
	CupHandler          *handler.CupHandler
	AdminViewsHandler   *handler.AdminViewsHandler
	AdminMarkHandler    *handler.AdminMarkHandler
	CareHandler         *handler.LearnerCareHandler
	WellbeingHandler    *handler.WellbeingViewsHandler
	CohortAdminHandler  *handler.CohortAdminHandler
	ActivityHandler     *handler.ActivityHandler
	StaffGuard          fiber.Handler
	CareRepo            *repository.CareRepository
	StaffRepo           *repository.StaffRepository
	SlackRepo           *repository.SlackRepository
	SlackService        *slack.Service
	SlackHandler        *handler.SlackHandler
	ReportRepo          *repository.ReportRepository
	ReportService       *report.Service
	ReportHandler       *handler.ReportHandler
	CalendarRepo        *repository.CalendarRepository
	CalendarHandler     *handler.CalendarHandler
	CohortListHandler   *handler.CohortListHandler
	TeamHandler         *handler.TeamHandler
	StampHandler        *handler.StampHandler
	HistoryHandler      *handler.HistoryHandler
	CosmeticHandler     *handler.CosmeticHandler
	GiftBoxHandler      *handler.GiftBoxHandler
	CharacterHandler    *handler.BaroCharacterHandler
	ShowcaseHandler     *handler.ShowcaseHandler
	GodEventHandler     *handler.GodEventHandler
	StartupStoryHandler *handler.StartupStoryHandler
	ChessStore          *chess.MongoStore
	ChessService        *chess.Service
	ChessHandler        *handler.ChessHandler

	AuditMiddleware fiber.Handler
}

func NewContainer(db *mongo.Database) *Container {
	c := &Container{DB: db}

	c.initRepositories()
	c.initStorage()
	c.initServices()
	c.initHandlers()

	return c
}

func (c *Container) initRepositories() {
	c.UserRepo = repository.NewUserRepository(c.DB)
	rawAttendance := repository.NewAttendanceRepository(c.DB)
	c.LearnerStatsRepo = repository.NewLearnerStatsRepository(c.DB)
	c.StatsKeeper = attendance.NewStatsKeeper(rawAttendance, c.LearnerStatsRepo)
	c.AttendanceRepo = attendance.TrackStats(rawAttendance, c.StatsKeeper)
	c.AttendanceCodeRepo = repository.NewAttendanceCodeRepository(c.DB)
	c.LeaveRepo = repository.NewLeaveRequestRepository(c.DB)
	c.HolidayRepo = repository.NewHolidayRepository(c.DB)
	c.TalkBoardRepo = repository.NewTalkBoardRepository(c.DB)
	c.NotificationRepo = repository.NewNotificationRepository(c.DB)
	c.CohortSettingsRepo = repository.NewCohortSettingsRepository(c.DB)
	c.StampRepo = repository.NewStampRepository(c.DB)
	c.CohortRepo = repository.NewCohortRepository(c.DB)
	c.AuditLogRepo = repository.NewAuditLogRepository(c.DB)
	c.GiftBoxRepo = repository.NewGiftBoxRepository(c.DB)
	c.CharacterRepo = repository.NewBaroCharacterRepository(c.DB)
	c.ShowcaseRepo = repository.NewShowcaseRepository(c.DB)
	c.GodEventRepo = repository.NewGodEventRepository(c.DB)
	c.StartupStoryRepo = repository.NewStartupStoryRepository(c.DB)
}

func (c *Container) initStorage() {
	s, err := storage.NewSupabaseStorage()
	if err != nil {
		log.Printf("WARNING: supabase storage not configured: %v", err)
		s = nil
	}
	c.StampStorage = s
}

func (c *Container) initServices() {
	c.UserService = userService.NewService(c.UserRepo)

	c.ReflectionService = reflectionService.NewService(c.DB)
	c.BarometerService = reflectionService.NewBarometerService(c.DB)
	c.LeaveService = leaveService.NewService(c.LeaveRepo, c.UserService)
	c.HolidayService = holiday.NewService(c.HolidayRepo, c.DB)
	c.CareEnergyService = userService.NewCareEnergyService(c.UserRepo, c.HolidayService)
	c.NotificationService = notificationService.NewService(c.NotificationRepo)
	c.BadgeService = userService.NewBadgeService(c.UserRepo, c.NotificationService)
	c.CosmeticService = userService.NewCosmeticService(c.UserRepo, c.NotificationService)
	rewardCatalog := append(c.CosmeticService.Catalog(), c.CosmeticService.CharacterCatalog()...)
	c.RewardService = reward.NewService(c.GiftBoxRepo, reward.NewSelector(reward.SystemRandom{}), rewardCatalog)
	c.CharacterService = character.NewService(c.CharacterRepo, character.SecurePicker{})
	c.CharacterGrowthService = character.NewGrowthService(c.UserRepo, c.HolidayService)
	c.CharacterOwnershipService = character.NewOwnershipService(c.CharacterRepo, character.SecurePicker{})
	c.CharacterEggService = character.NewEggService(c.CharacterRepo, character.SecurePicker{})
	c.GiftBoxService = giftbox.NewService(c.GiftBoxRepo, c.RewardService, c.CharacterEggService)
	c.ShowcaseService = showcase.NewService(c.ShowcaseRepo)
	c.GodEventService = godevent.NewService(c.GodEventRepo)
	c.MilestoneService = milestone.NewService(c.UserRepo, c.GiftBoxRepo, c.HolidayService)
	c.AchievementService = achievement.NewService(c.UserRepo, c.GiftBoxRepo, c.HolidayService)
	c.StartupStoryService = startupstory.NewService(c.StartupStoryRepo)

	c.AttendanceCodeService = attendance.NewCodeService(c.AttendanceCodeRepo, c.AttendanceRepo, c.UserService)
	c.AttendanceSubmissionService = attendance.NewSubmissionService(c.AttendanceRepo, c.UserService)
	c.AttendanceStatsService = attendance.NewStatsService(c.AttendanceRepo, c.UserService)
	c.AttendanceOverviewService = attendance.NewOverviewService(c.AttendanceRepo, c.AttendanceCodeRepo, c.UserService)
	c.AttendanceExportService = attendance.NewExportService(c.AttendanceRepo, c.UserService)
	c.CohortService = cohortService.NewService(c.CohortSettingsRepo)
	c.CupRepo = repository.NewCupRepository(c.DB)
	c.CupService = cup.NewService(c.CupRepo, c.CohortService)
	c.CheckinService = attendance.NewCheckinService(c.AttendanceRepo, c.LeaveRepo, c.UserService, c.CohortService, c.HolidayService, cohortService.IPAllowed)
	c.ProgressService = attendance.NewProgressService(c.AttendanceRepo, c.UserService, c.CohortService, c.HolidayService)
	c.ProgressService.SetChampionCheck(func(u domain.User) bool { return c.CupService.IsChampion(u, utils.GetThailandTime()) })
}

func (c *Container) initHandlers() {
	c.UserHandler = handler.NewUserHandler(c.UserService, c.CareEnergyService, c.MilestoneService, c.AchievementService, c.ProgressService)
	c.AdminHandler = handler.NewAdminHandler(c.UserService, c.BadgeService, c.CareEnergyService, c.ReflectionService, c.BarometerService)
	c.AttendanceHandler = handler.NewAttendanceHandler(
		c.AttendanceCodeService,
		c.AttendanceSubmissionService,
		c.AttendanceStatsService,
		c.AttendanceOverviewService,
		c.AttendanceExportService,
		c.UserService,
		c.CheckinService,
		c.ProgressService,
	)
	c.SlackRepo = repository.NewSlackRepository(c.DB)
	c.SlackService = slack.NewService(c.SlackRepo, slack.NewClient(), slack.KeyFromEnv())
	c.LeaveHandler = handler.NewLeaveHandler(c.LeaveService, c.UserService).WithLeaveProjection(handler.LeaveProjection{Records: c.AttendanceRepo}.Project).WithAlerts(c.SlackService)
	c.HolidayHandler = handler.NewHolidayHandler(c.HolidayService)
	c.TalkBoardHandler = handler.NewTalkBoardHandler(c.TalkBoardRepo, c.UserService)
	c.NotificationHandler = handler.NewNotificationHandler(c.NotificationService).WithUsers(c.UserService).WithSlack(c.SlackService)
	c.CohortHandler = handler.NewCohortHandler(c.CohortService)
	c.CupHandler = handler.NewCupHandler(c.CupService, c.UserService)
	c.AdminViewsHandler = handler.NewAdminViewsHandler(c.UserService, c.AttendanceRepo, c.LearnerStatsRepo, c.CohortService, c.HolidayService)
	c.AdminMarkHandler = handler.NewAdminMarkHandler(c.AttendanceSubmissionService, c.AttendanceRepo)
	c.CareRepo = repository.NewCareRepository(c.DB)
	c.StaffRepo = repository.NewStaffRepository(c.DB)
	c.SlackHandler = handler.NewSlackHandler(c.SlackService)
	c.TeamHandler = handler.NewTeamHandler(staff.NewTeam(c.StaffRepo))
	c.CareHandler = handler.NewLearnerCareHandler(c.CareRepo, c.UserService)
	c.WellbeingHandler = handler.NewWellbeingViewsHandler(c.UserService, c.AttendanceRepo, c.LearnerStatsRepo, c.HolidayService, c.CareRepo)
	c.WellbeingHandler.SetCohortSettings(c.CohortService.Get)
	c.ReportRepo = repository.NewReportRepository(c.DB)
	c.ReportService = report.NewService(c.ReportRepo, handler.ReportSource{WB: c.WellbeingHandler, Holidays: c.HolidayService, Cup: c.CupService}, c.SlackService).WithAppURL(slack.AppURL())
	c.ReportHandler = handler.NewReportHandler(c.ReportService)
	c.CalendarRepo = repository.NewCalendarRepository(c.DB)
	c.CohortListHandler = handler.NewCohortListHandler(repository.NewCohortListRepository(c.DB))
	c.CalendarHandler = handler.NewCalendarHandler(calendar.NewService(c.CalendarRepo), func(cohortNo int) (string, error) {
		st, err := c.CohortService.Get(cohortNo)
		return st.StartDate, err
	})
	c.ActivityHandler = handler.NewActivityHandler(c.AuditLogRepo, c.UserService)
	c.StaffGuard = handler.StaffGuard(c.UserService)
	c.CohortAdminHandler = handler.NewCohortAdminHandler(c.CohortService, handler.GroupStore{Lookup: c.UserService, Setter: repository.NewUserGroupsRepository(c.DB)})
	c.StampHandler = handler.NewStampHandler(c.StampRepo, c.CohortRepo, c.UserService, c.StampStorage)
	c.HistoryHandler = handler.NewHistoryHandler(c.AuditLogRepo, c.UserRepo)
	c.CosmeticHandler = handler.NewCosmeticHandler(c.CosmeticService)
	c.GiftBoxHandler = handler.NewGiftBoxHandler(c.GiftBoxService)
	c.CharacterHandler = handler.NewBaroCharacterHandler(c.CharacterService, c.CharacterGrowthService, c.CharacterOwnershipService)
	c.ShowcaseHandler = handler.NewShowcaseHandler(c.ShowcaseService)
	c.GodEventHandler = handler.NewGodEventHandler(c.GodEventService)
	c.StartupStoryHandler = handler.NewStartupStoryHandler(c.StartupStoryService)
	c.ChessStore = chess.NewMongoStore(c.DB)
	c.ChessService = chess.NewService(c.ChessStore, handler.ChessPeople{Users: c.UserService}, func(cohort int) (bool, string) {
		s, err := c.CohortService.Get(cohort)
		if err != nil {
			return false, ""
		}
		return s.ChessEnabled, s.GraduatedOn
	}, func() []int {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return c.ChessStore.EnabledCohorts(ctx)
	})
	c.ChessHandler = handler.NewChessHandler(c.ChessService)

	c.AuditMiddleware = middleware.AuditMiddleware(c.AuditLogRepo)
}
