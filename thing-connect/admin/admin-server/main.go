package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	adminapp "thing-connect/internal/admin"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/cache"
	admincache "thing-connect/internal/cache/admin"
	baseconfig "thing-connect/internal/config"
	"thing-connect/internal/db"
	"thing-connect/internal/dynamicconfig"
	"thing-connect/internal/installer"
	"thing-connect/internal/iplocation"
	"thing-connect/internal/logging"
	"thing-connect/internal/mqttc"
	"thing-connect/internal/objstore"
	"thing-connect/internal/servicestatus"
	adminmysql "thing-connect/internal/store/mysql/admin"
	installermysql "thing-connect/internal/store/mysql/installer"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/tirtcapi"
	"thing-connect/internal/userclient"
)

func main() {
	configPath := flag.String("c", "config.yaml", "admin-server config file")
	initAdmin := flag.Bool("init-admin", false, "create the first super administrator and exit")
	migrateOnly := flag.Bool("migrate-only", false, "apply core and admin database migrations and exit")
	migrationCheckOnly := flag.Bool("migration-check-only", false, "inspect pending core and admin database migrations without applying DDL")
	requireRuntimeTarget := flag.Bool("require-runtime-target", false, "require migration DSN to match every configured runtime service")
	initEmail := flag.String("init-email", "", "email for the first super administrator")
	initNickName := flag.String("init-nick-name", "", "nick name for the first super administrator")
	prepareSetup := flag.Bool("prepare-setup", false, "authorize a new empty deployment for one-time web setup")
	validateConfigBundle := flag.Bool("validate-config-bundle", false, "strictly validate required and configured optional service configs and exit")
	checkServiceConfig := flag.String("check-service-config", "", "read-only startup preflight for one business service and exit")
	checkServiceInstances := flag.Int("check-service-instances", 1, "instance count for startup preflight; MQTT multi-instance requires username authentication")
	deployRoot := flag.String("deploy-root", "", "deployment root used by first-run setup")
	setupPort := flag.Int("setup-port", 9000, "HTTP port used before the Admin config exists")
	setupBind := flag.String("setup-bind", "127.0.0.1", "listen address used only during first-run setup")
	setupStaticDir := flag.String("setup-static-dir", "static", "Admin Web static directory used during first-run setup")
	supervisorCTL := flag.String("supervisorctl", "supervisorctl", "service control client compatible with supervisorctl status/start")
	supervisorGroup := flag.String("supervisor-group", "thing-connect", "service control group")
	from := flag.String("analytics-backfill-from", "", "first Beijing date to archive (YYYY-MM-DD)")
	to := flag.String("analytics-backfill-to", "", "last Beijing date (default yesterday)")
	force := flag.Bool("analytics-backfill-force", false, "recompute finalized dates")
	flag.Parse()
	backfill := false
	flag.Visit(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, "analytics-backfill-") {
			backfill = true
		}
	})

	root, err := resolveDeployRoot(*deployRoot, *configPath)
	if err != nil {
		log.Fatal(err)
	}
	if backfill {
		if *initAdmin || *prepareSetup || *validateConfigBundle || *migrateOnly || *migrationCheckOnly || *checkServiceConfig != "" || *from == "" {
			log.Fatal("analytics backfill requires -analytics-backfill-from and a separate invocation")
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := runAnalyticsBackfill(ctx, root, *configPath, *from, *to, *force); err != nil {
			log.Fatalf("analytics backfill: %v", err)
		}
		log.Print("analytics backfill complete")
		return
	}
	setupOptions := installer.Options{
		DeployRoot: root, ConfigPath: *configPath, StaticDir: *setupStaticDir, HTTPPort: *setupPort, SetupBind: *setupBind,
		SupervisorCTL: *supervisorCTL, SupervisorGroup: *supervisorGroup,
	}
	if *validateConfigBundle {
		if err := installer.ValidateConfiguredServiceBundle(root); err != nil {
			log.Fatalf("validate configs: %v", err)
		}
		log.Print("all service configs are valid")
		return
	}
	if *prepareSetup {
		token, err := installer.PrepareFirstRun(setupOptions)
		if err != nil {
			log.Fatalf("prepare first-run setup: %v", err)
		}
		fmt.Printf("ThingConnect setup token (shown once): %s\n", token)
		return
	}
	mode, err := installer.DetectMode(setupOptions)
	if err != nil {
		log.Fatalf("detect first-run mode: %v", err)
	}
	if mode == installer.ModeFresh || mode == installer.ModeRecovery {
		if err := runSetupServer(setupOptions); err != nil {
			log.Fatalf("first-run setup: %v", err)
		}
		return
	}

	cfg, err := adminapp.LoadAppConfig(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	logging.Init(cfg.Log.Level, cfg.Log.Format)
	if *migrateOnly && *migrationCheckOnly {
		log.Fatal("-migrate-only and -migration-check-only cannot be used together")
	}
	if *migrateOnly || *migrationCheckOnly {
		if err := validateMigrationPreflight(context.Background(), root, cfg.Database.DSN, *requireRuntimeTarget); err != nil {
			log.Fatalf("migration preflight: %v", err)
		}
	}

	sqlDB, err := db.Open(cfg.Database)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer func() {
		if err := sqlDB.Close(); err != nil {
			log.Printf("close database: %v", err)
		}
	}()
	if *migrateOnly || *migrationCheckOnly {
		pending, err := mysqlmigrate.AdminMigrationsPending(sqlDB)
		if err != nil {
			log.Fatalf("inspect pending migrations: %v", err)
		}
		if *migrationCheckOnly {
			if pending {
				log.Print("migration_result=pending database migrations required")
			} else {
				log.Print("migration_result=unchanged database schema already current")
			}
			return
		}
		migrationCtx, stopMigration := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stopMigration()
		if pending {
			// MySQL DDL commits implicitly. Emit this marker before the first
			// possible DDL so deployment automation treats even a failed,
			// partially applied migration as a schema-changing attempt.
			log.Print("migration_result=change_possible pending migrations detected")
		}
		if err := mysqlmigrate.MigrateAdminContext(migrationCtx, sqlDB); err != nil {
			log.Fatalf("migrate: %v", err)
		}
		if pending {
			log.Print("migration_result=changed database migrations applied")
		} else {
			log.Print("migration_result=unchanged database schema already current")
		}
		return
	}
	if err := mysqlmigrate.RequireAdminSchemaCurrent(sqlDB); err != nil {
		log.Fatalf("schema: %v", err)
	}
	if strings.TrimSpace(*checkServiceConfig) != "" {
		if err := checkBusinessServiceConfig(context.Background(), root, strings.TrimSpace(*checkServiceConfig), sqlDB, *checkServiceInstances); err != nil {
			log.Printf("service config check: %v", err)
			if errors.Is(err, errBusinessConfigurationRequired) {
				os.Exit(78)
			}
			os.Exit(1)
		}
		log.Printf("service_config_check=passed service=%s", strings.TrimSpace(*checkServiceConfig))
		return
	}
	store := adminapp.NewStore(sqlDB)
	if err := store.SeedDefaults(context.Background()); err != nil {
		log.Fatalf("seed admin defaults: %v", err)
	}
	if *initAdmin {
		password := os.Getenv("ADMIN_INIT_PASSWORD")
		if *initEmail == "" || password == "" {
			log.Fatal("-init-email and ADMIN_INIT_PASSWORD are required for -init-admin")
		}
		hash, err := adminapp.HashAdminPassword(password)
		if err != nil {
			log.Fatal(err)
		}
		nickName := strings.TrimSpace(*initNickName)
		if nickName == "" {
			nickName = strings.SplitN(*initEmail, "@", 2)[0]
		}
		id, err := store.BootstrapAdmin(context.Background(), *initEmail, nickName, hash)
		if err != nil {
			log.Fatalf("initialize administrator: %v", err)
		}
		log.Printf("first administrator created: id=%d email=%s", id, strings.ToLower(*initEmail))
		return
	}

	cipher, err := adminapp.NewCipher(cfg.Security.ConfigEncryptionKeyID, cfg.Security.ConfigEncryptionKey)
	if err != nil {
		log.Fatalf("security: %v", err)
	}
	redisClient, err := cache.New(cfg.Redis)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer func() {
		if err := redisClient.Close(); err != nil {
			log.Printf("close redis: %v", err)
		}
	}()
	authService, err := adminapp.NewAuthService(store, cipher, cache.NewAdminMFAChallengeStore(redisClient), adminapp.AuthConfig{
		JWTSecret: cfg.Admin.JWTSecret, Issuer: cfg.Admin.Issuer,
		AccessTTL: cfg.Admin.AccessTTL, RefreshTTL: cfg.Admin.RefreshTTL,
		ChallengeTTL: cfg.Admin.ChallengeTTL, MFAEnabled: cfg.Admin.MFAIsEnabled(),
	})
	if err != nil {
		log.Fatalf("admin auth: %v", err)
	}
	access, err := adminapp.NewAccessController(context.Background(), sqlDB)
	if err != nil {
		log.Fatalf("admin RBAC: %v", err)
	}
	configService := adminapp.NewConfigService(sqlDB, adminapp.DefaultConfigRegistry(), cipher)
	if err := configService.MigratePlaintextSecrets(context.Background()); err != nil {
		log.Fatalf("migrate configuration secrets: %v", err)
	}
	if value, _, _, loadErr := configService.Resolved(context.Background(), "system", "mfa.policy", "global", ""); loadErr == nil {
		var policy struct {
			Enabled bool `json:"enabled"`
		}
		if json.Unmarshal(value, &policy) == nil {
			authService.SetMFAEnabled(policy.Enabled)
		}
	}
	if value, _, _, loadErr := configService.Resolved(context.Background(), "system", "admin.session_policy", "global", ""); loadErr == nil {
		var policy struct {
			AccessTTL   string `json:"access_ttl"`
			RefreshTTL  string `json:"refresh_ttl"`
			MaxSessions int    `json:"max_sessions"`
		}
		if json.Unmarshal(value, &policy) == nil {
			accessTTL, accessErr := time.ParseDuration(policy.AccessTTL)
			refreshTTL, refreshErr := time.ParseDuration(policy.RefreshTTL)
			if accessErr == nil && refreshErr == nil {
				authService.SetSessionPolicy(accessTTL, refreshTTL, policy.MaxSessions)
			}
		}
	}
	jobService, err := adminapp.NewJobService(sqlDB, cfg.Job.StorageDir, cfg.Job.MaxBytes)
	if err != nil {
		log.Fatalf("job service: %v", err)
	}
	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	go publishConfigEvents(workerCtx, configService, redisClient)
	go jobService.Run(workerCtx)

	files, err := adminapp.NewOTAFiles(cfg.OTAStorage)
	if err != nil {
		log.Fatal(err)
	}
	r := gin.New()
	if err := r.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		log.Fatalf("trusted proxies: %v", err)
	}
	r.Use(gin.Recovery(), logging.RequestID("admin"), securityHeaders(files), requestBodyLimit(1024*1024), logging.BodyLog(), gin.Logger())
	r.GET("/health/live", func(c *gin.Context) { apiresp.OK(c, gin.H{"status": "live"}) })
	r.GET("/health/ready", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := sqlDB.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, apiresp.JSON{Code: 503, Msg: "not ready"})
			return
		}
		if err := redisClient.Ping(ctx).Err(); err != nil {
			c.JSON(http.StatusServiceUnavailable, apiresp.JSON{Code: 503, Msg: "not ready"})
			return
		}
		apiresp.OK(c, gin.H{"status": "ready"})
	})
	unbinder, err := userclient.NewUnbinder(cfg.UserInternalURL, cfg.Internal.Key)
	if err != nil {
		log.Fatal(err)
	}
	deviceService := adminapp.NewDeviceService(unbinder, store)
	refreshSite, err := registerWebsite(r, adminWebDirectory(cfg.Server.StaticDir), root, sqlDB, configService)
	if err != nil {
		log.Fatalf("official website: %v", err)
	}
	boardService := adminapp.NewBoardService(adminmysql.NewBoardCommandStore(sqlDB), refreshSite)
	boardImageService, err := adminapp.NewBoardImageService(filepath.Join(root, "var", "board-images"))
	if err != nil {
		log.Fatalf("board image service: %v", err)
	}
	configTester := adminapp.NewConfigTester(configService, adminMQTTConnectionProbe{})
	configTester.SetOTAProbeStorage(cfg.OTAStorage)
	configTester.SetRecognitionStorageProbe(cfg.RecognitionStorage)
	fleet := servicestatus.NewAggregator(redisClient)
	userStatus := adminapp.NewUserStatusService(adminmysql.UserStatusStore{DB: sqlDB}, cache.UserRevocations{Client: redisClient}, cache.NewWatchRevokeQueue(redisClient))
	adminHTTP := adminapp.NewHTTPServer(store, authService, access, configService, configTester, fleet, redisClient, jobService, deviceService, userStatus, cfg.Admin.CookieSecure)
	ipDirectory := resolveIPDB(root, cfg)
	geoDirs := dataDirs(root, cfg.Geo.Directory, cfg.ExternalData.Directory, "geo")
	ipReader, ipErr := iplocation.Open(ipDirectory.path)
	if ipErr != nil {
		log.Printf("IP attribution database partially unavailable: %v", ipErr)
	}
	defer func() {
		if err := ipReader.Close(); err != nil {
			log.Printf("close IP databases: %v", err)
		}
	}()
	overview := adminapp.NewOverviewService(adminmysql.NewOverview(sqlDB), admincache.NewAdminPresenceReader(redisClient), ipReader)
	activity := admincache.NewActivityReader(redisClient)
	overview.SetActivityReader(activity)
	overview.SetCache(admincache.NewOverview(redisClient))
	rollupDone := make(chan struct{})
	rollup := adminapp.NewAnalyticsRollup(adminmysql.NewRollup(sqlDB), activity, ipReader)
	go func() { defer close(rollupDone); rollup.Run(workerCtx) }()
	adminHTTP.SetOverview(overview)
	adminHTTP.SetExternalDataStatus(func() adminapp.ExternalDataStatus {
		ip := ipReader.Status()
		ip.Source = ipDirectory.source
		return adminapp.ExternalDataStatus{IPDB: ip, Geo: geoDirs.status()}
	})
	adminHTTP.SetResourceQueries(adminapp.NewResourceService(adminmysql.NewResourceReadStore(sqlDB), admincache.NewAdminPresenceReader(redisClient), ipReader))
	adminHTTP.SetVoipCancellationQueries(adminmysql.NewVoipCancellationQueries(sqlDB))
	adminHTTP.SetSMSLogs(adminmysql.NewSMSLogs(sqlDB))
	recService := adminapp.NewRecognitionService(adminmysql.NewRecognitionStore(sqlDB))
	recService.SetAuditor(store.Audit)
	recService.SetStorageChecker(func(ctx context.Context) bool {
		val, _, rev, err := configService.Resolved(ctx, "recognition-server", "recognition.storage", "global", "")
		if err == nil && rev > 0 {
			parsed, perr := objstore.ParseConfig(val)
			return perr == nil && parsed.Enabled
		}
		return cfg.RecognitionStorage.Enabled
	})
	recService.SetStorageClient(func(ctx context.Context) (*objstore.Client, error) {
		val, secrets, rev, err := configService.Resolved(ctx, "recognition-server", "recognition.storage", "global", "")
		if err == nil && rev > 0 {
			parsed, perr := objstore.ResolveConfig(val, secrets)
			if perr != nil {
				return nil, perr
			}
			return objstore.New(parsed)
		}
		return objstore.New(cfg.RecognitionStorage)
	})
	adminHTTP.SetRecognitionService(recService)
	notifier, err := newDeviceOTANotifier(cfg.DeviceInternalURL, cfg.Internal.Key)
	if err != nil {
		log.Fatal(err)
	}
	applyOTAStorage(workerCtx, configService, files)
	adminHTTP.SetOTA(adminapp.NewOTAService(adminmysql.NewOTACommands(sqlDB), notifier, store, fleet), files)
	adminHTTP.SetBoardService(boardService)
	adminHTTP.SetRoleTypeService(adminapp.NewRoleTypeService(adminmysql.NewRoleTypeStore(sqlDB), tirtcapi.NewRoleTypeVoices(directConfigLoader{service: configService})))
	adminHTTP.SetBoardImageService(boardImageService)
	adminHTTP.SetServiceCommandRoot(root)
	if value, _, _, loadErr := configService.Resolved(context.Background(), "system", "admin.session_policy", "global", ""); loadErr == nil {
		var policy struct {
			LoginWindow string `json:"login_window"`
			LoginMax    int64  `json:"login_max_attempts"`
			MFAWindow   string `json:"mfa_window"`
			MFAMax      int64  `json:"mfa_max_attempts"`
		}
		if json.Unmarshal(value, &policy) == nil {
			loginWindow, loginErr := time.ParseDuration(policy.LoginWindow)
			mfaWindow, mfaErr := time.ParseDuration(policy.MFAWindow)
			if loginErr == nil && mfaErr == nil {
				adminHTTP.SetAuthRatePolicy(loginWindow, policy.LoginMax, mfaWindow, policy.MFAMax)
			}
		}
	}
	reconciled := make(chan struct{})
	go func() {
		defer close(reconciled)
		reconcileAdminRuntimeConfig(workerCtx, configService, authService, adminHTTP, files, refreshSite)
	}()
	adminHTTP.Register(r)
	adminHTTP.RegisterInternal(r, cfg.Internal.Key)
	setupOptions.StaticDir = cfg.Server.StaticDir
	setupOptions.RuntimeDatabaseDSN = cfg.Database.DSN
	bootstrap := newInstaller(setupOptions)
	newSetupHTTP(bootstrap).Register(r)
	serveStatic(r, cfg.Server.StaticDir, geoDirs)

	server := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Server.HTTPPort), Handler: r,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	go func() {
		log.Printf("admin-server listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("admin-server: %v", err)
		}
	}()
	if _, err := bootstrap.ReconcileRuntime(context.Background()); err != nil && !errors.Is(err, installer.ErrPlanStale) && !errors.Is(err, installer.ErrInstallBusy) {
		log.Printf("reconcile first-run state: %v", err)
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	stopWorker()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("admin-server shutdown: %v", err)
	}
	select {
	case <-rollupDone:
	case <-ctx.Done():
		log.Printf("analytics shutdown: %v", ctx.Err())
	}
	select {
	case <-reconciled:
	case <-ctx.Done():
		log.Printf("website reconciliation shutdown: %v", ctx.Err())
	}
	if err := bootstrap.Shutdown(ctx); err != nil {
		log.Printf("installer shutdown: %v", err)
	}
}

type directConfigLoader struct{ service *adminapp.ConfigService }

func (loader directConfigLoader) Load(ctx context.Context, namespace, key string) (dynamicconfig.Snapshot, error) {
	value, secrets, revision, err := loader.service.Resolved(ctx, namespace, key, "global", "")
	return dynamicconfig.Snapshot{Value: value, Secrets: secrets, Revision: revision}, err
}

type adminMQTTConnectionProbe struct{}

func (adminMQTTConnectionProbe) Probe(ctx context.Context, connection adminapp.MQTTConnection) error {
	return mqttc.Probe(ctx, adminMQTTProbeConfig(connection))
}

func adminMQTTProbeConfig(connection adminapp.MQTTConnection) baseconfig.MQTTCfg {
	probeConfig := baseconfig.MQTTCfg{
		Broker: connection.Broker, Username: connection.Username,
		ClientID: connection.ClientID, Password: connection.Password,
	}
	if probeConfig.ClientID != "" {
		// Fixed ClientID mode authenticates with username=ClientID. The Admin
		// probe keeps that username but lets mqttc.Probe generate a temporary
		// ClientID so an online service is not disconnected by the test.
		probeConfig.Username = probeConfig.ClientID
		probeConfig.ClientID = ""
	}
	return probeConfig
}

var errBusinessConfigurationRequired = errors.New("业务服务必填配置未完成")

func checkBusinessServiceConfig(ctx context.Context, root, serviceName string, sqlDB *sqlx.DB, instances int) error {
	if instances < 1 || instances > 32 {
		return errors.New("服务实例数必须为 1-32")
	}
	if err := installer.ValidateConfiguredBusinessService(root, serviceName); err != nil {
		return err
	}
	configService := adminapp.NewConfigService(sqlDB, adminapp.DefaultConfigRegistry(), nil)
	statuses, err := configService.BlockingStatus(ctx, serviceName)
	if err != nil {
		return fmt.Errorf("读取必填配置失败: %w", err)
	}
	missing := make([]string, 0)
	for _, status := range statuses {
		if !status.Configured {
			missing = append(missing, fmt.Sprintf("%s/%s（%s）", status.Namespace, status.ConfigKey, status.Reason))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s: %s；请登录 Admin 配置后重试", errBusinessConfigurationRequired, serviceName, strings.Join(missing, "、"))
	}
	serviceConfig, err := baseconfig.LoadFile(filepath.Join(root, serviceName, "config.yaml"))
	if err != nil {
		return err
	}
	serviceDB, err := db.Open(serviceConfig.Database)
	if err != nil {
		return fmt.Errorf("%s MySQL 连接检查失败: %w", serviceName, err)
	}
	if err := mysqlmigrate.RequireSchemaCurrent(serviceDB); err != nil {
		_ = serviceDB.Close()
		return fmt.Errorf("%s 数据库版本检查失败: %w", serviceName, err)
	}
	_ = serviceDB.Close()
	redisClient, err := cache.New(serviceConfig.Redis)
	if err != nil {
		return fmt.Errorf("%s Redis 连接检查失败: %w", serviceName, err)
	}
	_ = redisClient.Close()
	if installer.ServiceUsesMQTT(serviceName) {
		mqttConfig, _, err := dynamicconfig.ResolveMQTT(ctx, directConfigLoader{service: configService}, serviceName, serviceConfig.MQTT)
		if err != nil {
			return fmt.Errorf("%s MQTT 配置检查失败: %w", serviceName, err)
		}
		if err := validateInstanceMQTT(mqttConfig, instances); err != nil {
			return fmt.Errorf("%s: %w", serviceName, err)
		}
		probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		probe := mqttc.Probe
		if serviceName == "device-server" {
			probe = mqttc.ProbePresence
		}
		if err := probe(probeCtx, mqttConfig); err != nil {
			return fmt.Errorf("%s MQTT 连接、认证或订阅检查失败: %w", serviceName, err)
		}
	}
	return nil
}

// Check the resolved Admin/YAML configuration before connecting a probe or
// launching another process with a potentially conflicting MQTT ClientID.
func validateInstanceMQTT(cfg baseconfig.MQTTCfg, instances int) error {
	if instances > 1 && cfg.AuthMode() != "username" {
		return errors.New("多实例要求 MQTT username 认证；请在 Admin 发布独立服务账号后重试")
	}
	return nil
}

func validateMigrationPreflight(ctx context.Context, root, migrationDSN string, requireRuntime bool) error {
	assessment, err := installermysql.New().InspectDSN(ctx, migrationDSN)
	if err != nil {
		return err
	}
	switch assessment.Class {
	case installer.DatabaseEmpty, installer.DatabaseManagedOlder, installer.DatabaseManagedCurrent:
	default:
		return fmt.Errorf("target database class %s is not safe for explicit migration", assessment.Class)
	}
	if !requireRuntime {
		return nil
	}
	return installer.ValidateConfiguredRuntimeTarget(root, migrationDSN)
}

func newInstaller(options installer.Options) *installer.Bootstrap {
	return installer.New(options, installer.Dependencies{
		Database: installermysql.New(),
		Bundles:  installer.NewFileBundleStore(options),
		Probes:   installer.NewStandardProber(),
	})
}

func runSetupServer(options installer.Options) error {
	bootstrap := newInstaller(options)
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		return err
	}
	router.Use(gin.Recovery(), securityHeaders(), requestBodyLimit(128*1024), gin.Logger())
	router.GET("/health/live", func(c *gin.Context) { apiresp.OK(c, gin.H{"status": "live", "mode": "setup"}) })
	router.GET("/health/ready", func(c *gin.Context) {
		c.JSON(http.StatusServiceUnavailable, apiresp.JSON{Code: 503, Msg: "等待首次安装完成"})
	})
	newSetupHTTP(bootstrap).Register(router)
	serveStatic(router, options.StaticDir, nil)
	server := &http.Server{
		Addr: net.JoinHostPort(options.SetupBind, fmt.Sprintf("%d", options.HTTPPort)), Handler: router,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("admin-server first-run setup listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-serverErrors:
		return err
	case <-quit:
	case <-bootstrap.RestartRequested():
		log.Print("first-run configuration committed; restarting into normal Admin mode")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(ctx)
	if err := bootstrap.Shutdown(ctx); err != nil && shutdownErr == nil {
		shutdownErr = err
	}
	return shutdownErr
}

func resolveDeployRoot(configured, configPath string) (string, error) {
	if strings.TrimSpace(configured) != "" {
		root, err := filepath.Abs(configured)
		if err != nil {
			return "", err
		}
		if root == string(filepath.Separator) {
			return "", fmt.Errorf("deploy-root cannot be the filesystem root")
		}
		return root, nil
	}
	absConfig, err := filepath.Abs(configPath)
	if err != nil {
		return "", err
	}
	serviceDir := filepath.Dir(absConfig)
	if filepath.Base(serviceDir) == "admin-server" {
		parent := filepath.Dir(serviceDir)
		if filepath.Base(parent) == "admin" {
			return filepath.Dir(parent), nil
		}
		return parent, nil
	}
	if executable, execErr := os.Executable(); execErr == nil {
		execDir := filepath.Dir(executable)
		if filepath.Base(execDir) == "admin-server" {
			return filepath.Dir(execDir), nil
		}
	}
	return filepath.Dir(absConfig), nil
}

func securityHeaders(storage ...*adminapp.OTAFiles) gin.HandlerFunc {
	return func(c *gin.Context) {
		headers := c.Writer.Header()
		headers.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; media-src 'self' https:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		if len(storage) > 0 {
			if origin := storage[0].UploadOrigin(); origin != "" {
				const directive = "connect-src 'self'"
				headers.Set("Content-Security-Policy", strings.Replace(headers.Get("Content-Security-Policy"), directive, directive+" "+origin, 1))
			}
		}
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("X-Frame-Options", "DENY")
		headers.Set("Referrer-Policy", "no-referrer")
		headers.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(c.Request.URL.Path, "/v1/admin/") {
			headers.Set("Cache-Control", "no-store")
		}
		c.Next()
	}
}

func requestBodyLimit(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil && !strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		}
		c.Next()
	}
}

func reconcileAdminRuntimeConfig(ctx context.Context, configs *adminapp.ConfigService, auth *adminapp.AuthService, server *adminapp.HTTPServer, files *adminapp.OTAFiles, refreshSite func(context.Context) error) {
	revisions := map[string]int64{}
	apply := func() {
		if refreshSite != nil {
			if err := refreshSite(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("官网生成失败，将自动重试: %v", err)
			}
		}
		applyOTAStorage(ctx, configs, files)
		if value, _, revision, err := configs.Resolved(ctx, "system", "mfa.policy", "global", ""); err == nil && revision > revisions["mfa.policy"] {
			var policy struct {
				Enabled bool `json:"enabled"`
			}
			if json.Unmarshal(value, &policy) == nil {
				auth.SetMFAEnabled(policy.Enabled)
				revisions["mfa.policy"] = revision
			}
		}
		if value, _, revision, err := configs.Resolved(ctx, "system", "admin.session_policy", "global", ""); err == nil && revision > revisions["admin.session_policy"] {
			var policy struct {
				AccessTTL   string `json:"access_ttl"`
				RefreshTTL  string `json:"refresh_ttl"`
				MaxSessions int    `json:"max_sessions"`
				LoginWindow string `json:"login_window"`
				LoginMax    int64  `json:"login_max_attempts"`
				MFAWindow   string `json:"mfa_window"`
				MFAMax      int64  `json:"mfa_max_attempts"`
			}
			if json.Unmarshal(value, &policy) == nil {
				accessTTL, accessErr := time.ParseDuration(policy.AccessTTL)
				refreshTTL, refreshErr := time.ParseDuration(policy.RefreshTTL)
				loginWindow, loginErr := time.ParseDuration(policy.LoginWindow)
				mfaWindow, mfaErr := time.ParseDuration(policy.MFAWindow)
				if accessErr == nil && refreshErr == nil && loginErr == nil && mfaErr == nil {
					auth.SetSessionPolicy(accessTTL, refreshTTL, policy.MaxSessions)
					server.SetAuthRatePolicy(loginWindow, policy.LoginMax, mfaWindow, policy.MFAMax)
					revisions["admin.session_policy"] = revision
				}
			}
		}
	}
	apply()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			apply()
		}
	}
}

func publishConfigEvents(ctx context.Context, configs *adminapp.ConfigService, redisClient *redis.Client) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if _, err := configs.PublishPending(ctx, redisClient, 50); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("publish config events: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func adminWebDirectory(configured string) string {
	candidates := []string{configured, "admin/admin-web/dist"}
	if executable, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(executable), "static"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

type dataDir struct{ path, source string }
type directories []dataDir

func dataDirs(root, explicit, external, kind string) directories {
	resolve := func(dir string) string {
		if filepath.IsAbs(dir) {
			return dir
		}
		return filepath.Join(root, dir)
	}
	if explicit != "" {
		return directories{{resolve(explicit), "explicit"}}
	}
	if external != "" {
		return directories{{filepath.Join(resolve(external), kind), "external_data"}}
	}
	return directories{{filepath.Join(root, "external-data", kind), "default"}, {filepath.Join(root, "admin-server", kind), "legacy"}}
}

func resolveIPDB(root string, cfg *adminapp.AppConfig) dataDir {
	dirs := dataDirs(root, cfg.IPLocation.Directory, cfg.ExternalData.Directory, "ipdb")
	for _, dir := range dirs {
		if len(dirs) == 1 || iplocation.HasDatabase(dir.path) {
			return dir
		}
	}
	return dataDir{dirs[0].path, "none"}
}

func (dirs directories) lookup(name string) (dataDir, os.FileInfo, int) {
	for _, dir := range dirs {
		directory, err := os.Lstat(filepath.Clean(dir.path))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !directory.IsDir() {
			return dir, nil, http.StatusNotFound
		}
		info, err := os.Lstat(filepath.Join(dir.path, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return dir, nil, http.StatusNotFound
		}
		if info.Size() > geoFileLimit {
			return dir, nil, http.StatusRequestEntityTooLarge
		}
		return dir, info, http.StatusOK
	}
	if len(dirs) == 1 {
		return dirs[0], nil, http.StatusNotFound
	}
	return dataDir{source: "none"}, nil, http.StatusNotFound
}

func (dirs directories) status() adminapp.GeoStatus {
	dir, _, code := dirs.lookup("china.json")
	_, _, meta := dirs.lookup("meta.json")
	return adminapp.GeoStatus{Available: code == http.StatusOK, HasMeta: meta == http.StatusOK, Source: dir.source}
}

const geoFileLimit = 20 << 20

func acceptsGzip(header string) bool {
	wildcard := false
	for _, entry := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(entry, ";")
		quality := 1.0
		for _, param := range strings.Split(params, ";") {
			key, value, _ := strings.Cut(param, "=")
			if strings.EqualFold(strings.TrimSpace(key), "q") {
				q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				if err != nil || q < 0 || q > 1 {
					q = 0
				}
				quality = q
			}
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "gzip":
			return quality > 0
		case "*":
			wildcard = quality > 0
		}
	}
	return wildcard
}

// Only regular files are public. Compare the opened descriptor with the original entry.
func readGeoFile(dirs directories, name string) ([]byte, int) {
	dir, info, status := dirs.lookup(name)
	if status != http.StatusOK {
		return nil, status
	}
	path := filepath.Join(dir.path, name)
	file, err := os.Open(path)
	if err != nil {
		return nil, http.StatusNotFound
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, http.StatusNotFound
	}
	if opened.Size() > geoFileLimit {
		return nil, http.StatusRequestEntityTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(file, geoFileLimit+1))
	if err != nil {
		return nil, http.StatusInternalServerError
	}
	if len(data) > geoFileLimit {
		return nil, http.StatusRequestEntityTooLarge
	}
	return data, http.StatusOK
}

// Limit concurrent reads per file and cache the compressed representation by content.
func geoFile(dir directories, name string) gin.HandlerFunc {
	var mu sync.Mutex
	var compressed []byte
	var cachedDigest [sha256.Size]byte
	snapshot := func(encode bool) ([]byte, int) {
		mu.Lock()
		defer mu.Unlock()
		data, status := readGeoFile(dir, name)
		if status != http.StatusOK || !encode {
			return data, status
		}
		digest := sha256.Sum256(data)
		if compressed == nil || digest != cachedDigest {
			var buf bytes.Buffer
			writer := gzip.NewWriter(&buf)
			if _, err := writer.Write(data); err != nil {
				return nil, http.StatusInternalServerError
			}
			if err := writer.Close(); err != nil {
				return nil, http.StatusInternalServerError
			}
			compressed, cachedDigest = buf.Bytes(), digest
		}
		return compressed, http.StatusOK
	}
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.Writer.Header().Add("Vary", "Accept-Encoding")
		encode := acceptsGzip(strings.Join(c.Request.Header.Values("Accept-Encoding"), ","))
		data, status := snapshot(encode)
		if status != http.StatusOK {
			c.Status(status)
			return
		}
		if encode {
			c.Header("Content-Encoding", "gzip")
		}
		c.Header("Content-Type", "application/json; charset=utf-8")
		c.Header("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(data)))
		http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(data))
	}
}

func serveStatic(r *gin.Engine, configured string, geoDir directories) {
	if len(geoDir) > 0 {
		r.GET("/admin/geo/china.json", geoFile(geoDir, "china.json"))
		r.GET("/admin/geo/meta.json", geoFile(geoDir, "meta.json"))
	}
	if candidate := adminWebDirectory(configured); candidate != "" {
		assetsDir := filepath.Join(candidate, "assets")
		assetsCache := func(c *gin.Context) {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
			c.Next()
		}
		r.Group("/assets", assetsCache).Static("/", assetsDir)
		r.Group("/admin/assets", assetsCache).Static("/", assetsDir)
		favicon := filepath.Join(candidate, "favicon.svg")
		if _, err := os.Stat(favicon); err == nil {
			r.StaticFile("/favicon.svg", favicon)
			r.StaticFile("/admin/favicon.svg", favicon)
		}
		index := filepath.Join(candidate, "index.html")
		r.NoRoute(func(c *gin.Context) {
			if c.Request.URL.Path == "/admin/geo" || strings.HasPrefix(c.Request.URL.Path, "/admin/geo/") {
				c.Status(http.StatusNotFound)
				return
			}
			if strings.HasPrefix(c.Request.URL.Path, "/v1/") {
				c.JSON(http.StatusNotFound, apiresp.JSON{Code: 404, Msg: "接口不存在"})
				return
			}
			if c.Request.URL.Path == "/" {
				c.Redirect(http.StatusFound, "/admin/")
				return
			}
			if !strings.HasPrefix(c.Request.URL.Path, "/admin/") && c.Request.URL.Path != "/admin" {
				c.Status(http.StatusNotFound)
				return
			}
			c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
			c.Header("Pragma", "no-cache")
			c.File(index)
		})
		return
	}
	log.Printf("admin-web static directory not found: %s", configured)
}

func applyOTAStorage(ctx context.Context, configs *adminapp.ConfigService, files *adminapp.OTAFiles) {
	value, secrets, revision, err := configs.Resolved(ctx, "system", "ota.storage", "global", "")
	if err == nil {
		err = files.Apply(value, secrets, revision)
	}
	if err != nil {
		log.Print("无法加载固件对象存储配置")
	}
}

func runAnalyticsBackfill(ctx context.Context, root, path, from, to string, force bool) error {
	cfg, err := adminapp.LoadAppConfig(path)
	if err != nil {
		return err
	}
	sqlDB, err := db.Open(cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = sqlDB.Close() }()
	if err := mysqlmigrate.RequireAdminSchemaCurrent(sqlDB); err != nil {
		return err
	}
	reader, err := iplocation.Open(resolveIPDB(root, cfg).path)
	if err != nil {
		log.Print("IP attribution database partially unavailable")
	}
	defer func() { _ = reader.Close() }()
	client, err := cache.New(cfg.Redis)
	if err != nil {
		log.Print("Redis unavailable, activity counts will be NULL")
	}
	if client != nil {
		defer func() { _ = client.Close() }()
	}
	return adminapp.NewAnalyticsRollup(adminmysql.NewRollup(sqlDB), admincache.NewActivityReader(client), reader).Backfill(ctx, from, to, force)
}
