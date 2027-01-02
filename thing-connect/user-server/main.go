package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/adminmail"
	"thing-connect/internal/analytics"
	"thing-connect/internal/bindlimit"
	"thing-connect/internal/boardcatalog"
	"thing-connect/internal/cache"
	"thing-connect/internal/cataloghttp"
	cleanupoutbox "thing-connect/internal/cleanup"
	"thing-connect/internal/config"
	"thing-connect/internal/db"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/dynamicconfig"
	"thing-connect/internal/logging"
	mailerpkg "thing-connect/internal/mailer"
	"thing-connect/internal/mqttc"
	"thing-connect/internal/playercontrols"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/queuehealth"
	"thing-connect/internal/requestguard"
	"thing-connect/internal/service"
	"thing-connect/internal/servicestatus"
	"thing-connect/internal/sitebrand"
	mysqlstore "thing-connect/internal/store/mysql"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/userauth"
	"thing-connect/internal/weblanguage"
	"thing-connect/internal/webnav"
	"thing-connect/internal/webui"
	usrhandler "thing-connect/user-server/handler"
)

//go:embed user-i18n.json
var languageMessages string

func main() {
	cfgPath := config.ParseFlags()
	cfg := config.Load(cfgPath)

	logging.Init(cfg.Log.Level, cfg.Log.Format)

	service.RegisterErrors()

	sqlDB, err := db.Open(cfg.Database)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	if err := mysqlmigrate.RequireSchemaCurrent(sqlDB); err != nil {
		log.Fatalf("schema: %v", err)
	}

	rdb, err := cache.New(cfg.Redis)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	dynamicClient, err := dynamicconfig.New(cfg.Admin.ServerURL, cfg.Internal.Key, rdb)
	if err != nil {
		log.Fatalf("dynamic config: %v", err)
	}
	startupConfigCtx, cancelStartupConfig := context.WithTimeout(context.Background(), 10*time.Second)
	mqttConfig, _, err := dynamicconfig.ResolveMQTT(startupConfigCtx, dynamicClient, "user-server", cfg.MQTT)
	cancelStartupConfig()
	if err != nil {
		log.Fatalf("mqtt config: %v", err)
	}
	broker, err := mqttc.New(mqttConfig, rdb)
	if err != nil {
		log.Fatalf("mqtt: %v", err)
	}

	svcCfg := service.ServiceConfig{
		QuotaPerUser:     cfg.Service.QuotaPerUser,
		CodeTTL:          cfg.Service.CodeTTL,
		RateLimitWindow:  cfg.Service.RateLimitWindow,
		RateLimitMaxHits: cfg.Service.RateLimitMaxHits,
		TokenExpiry:      cfg.Service.TokenExpiry,
		MQTTACKTimeout:   cfg.Service.MQTTACKTimeout,
	}
	// Email verification has its own policy and does not inherit the device
	// binding code's historical 190-second lifetime.
	svcCfg.CodeTTL = 5 * time.Minute

	userStore := mysqlstore.NewUserStore(sqlDB)
	bindStore := mysqlstore.NewBindStore(sqlDB)
	cacheStore := mysqlstore.NewCacheStore(rdb)

	userSvc := service.NewUserService(userStore, cacheStore, nil, mailerpkg.DisabledMailer{}, cfg.JWTSecret, svcCfg)
	phoneCodes, err := service.NewPhoneCodes(cache.NewPhoneCodeStore(rdb), []byte(cfg.Internal.Key))
	if err != nil {
		log.Fatalf("phone codes: %v", err)
	}
	collector := analytics.New("user-server", mysqlstore.NewAnalytics(sqlDB), cache.NewAnalyticsHLL(rdb))
	userSvc.RecordActiveUser = collector.RecordActiveUser
	userSvc.RecordUserLogin = collector.RecordUserLogin
	phoneAuth, err := service.NewPhoneAuth(userStore, userSvc, phoneCodes, mysqlstore.NewSMSDeliveryLog(sqlDB))
	if err != nil {
		log.Fatalf("phone auth: %v", err)
	}
	passwordResetMailQueue, err := service.NewInMemoryPasswordResetEmailQueue(userSvc.DeliverPasswordResetCode, cache.NewPasswordResetMailGate(rdb))
	if err != nil {
		log.Fatalf("password reset email queue: %v", err)
	}
	userSvc.SetPasswordResetEmailQueue(passwordResetMailQueue)

	bindAttemptPolicy, err := cfg.BindAttempt.Policy()
	if err != nil {
		log.Fatalf("bind attempt config: %v", err)
	}
	bindAttempts, err := bindlimit.New(&cache.BindAttemptStore{Client: rdb}, bindAttemptPolicy)
	if err != nil {
		log.Fatalf("bind attempt limiter: %v", err)
	}
	revoker := devicewatch.NewRevokeDispatcher(cache.NewWatchRevokeQueue(rdb), broker)
	bindSvc := service.NewBindService(bindStore, cacheStore, broker, bindAttempts, svcCfg, revoker)
	profileSvc := deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(sqlDB))
	dynamicClient, dynamicRefs, err := userDynamicConfig(dynamicClient, cfg.Tirtc, userSvc, bindSvc, phoneAuth)
	if err != nil {
		log.Fatalf("dynamic config: %v", err)
	}
	dynamicRefs = append(dynamicRefs, dynamicconfig.Ref{Namespace: "user-server", Key: "user.bind_attempt_policy", Apply: func(snapshot dynamicconfig.Snapshot) error {
		if snapshot.Revision == 0 {
			return bindAttempts.Update(bindAttemptPolicy)
		}
		policy, err := bindlimit.ParseConfig(snapshot.Value)
		if err != nil {
			return err
		}
		return bindAttempts.Update(policy)
	}})
	presenceReader := redisview.DeviceList{Client: rdb}
	shareSvc, err := deviceshare.New(mysqlstore.NewDeviceShares(sqlDB), presenceReader, cfg.DeviceShare, revoker)
	if err != nil {
		log.Fatalf("device share service: %v", err)
	}
	shareSvc.RecordClaim = func(device string) { collector.Record(analytics.DeviceShareClaim, device) }
	shareFallback, err := json.Marshal(cfg.DeviceShare)
	if err != nil {
		log.Fatalf("device share policy: %v", err)
	}
	dynamicRefs = append(dynamicRefs, dynamicconfig.Ref{Namespace: "user-server", Key: deviceshare.ConfigKey, Fallback: shareFallback, Apply: func(snapshot dynamicconfig.Snapshot) error {
		if snapshot.Revision == 0 {
			return shareSvc.UpdatePolicy(cfg.DeviceShare)
		}
		policy, err := deviceshare.ParsePolicy(snapshot.Value)
		if err != nil {
			return err
		}
		return shareSvc.UpdatePolicy(policy)
	}})
	navigation, err := webnav.New(cfg.Navigation)
	if err != nil {
		log.Fatalf("navigation config: %v", err)
	}
	dynamicRefs = append(dynamicRefs, dynamicconfig.Ref{Namespace: "user-server", Key: "web.navigation", Apply: func(snapshot dynamicconfig.Snapshot) error {
		return navigation.Apply(snapshot.Value, snapshot.Revision)
	}})
	language, err := weblanguage.New(cfg.Web.Language)
	if err != nil {
		log.Fatalf("web language: %v", err)
	}
	dynamicRefs = append(dynamicRefs, dynamicconfig.Ref{Namespace: "user-server", Key: "web.language", Apply: func(snapshot dynamicconfig.Snapshot) error { return language.Apply(snapshot.Value, snapshot.Revision) }})
	site, err := sitebrand.New(cfg.Web.Site)
	if err != nil {
		log.Fatalf("site config: %v", err)
	}
	dynamicRefs = append(dynamicRefs, dynamicconfig.Ref{Namespace: "user-server", Key: "web.site", Apply: func(snapshot dynamicconfig.Snapshot) error { return site.Apply(snapshot.Value, snapshot.Revision) }})
	configCtx, cancelConfig := context.WithTimeout(context.Background(), 10*time.Second)
	if err := dynamicClient.ApplyInitial(configCtx, dynamicRefs); err != nil {
		cancelConfig()
		log.Fatalf("dynamic config: %v", err)
	}
	cancelConfig()

	staticDir := findStaticDir()

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		log.Fatalf("trusted proxies: %v", err)
	}
	r.Use(gin.Recovery(), logging.RequestID("user"), logging.BodyLog(), gin.Logger())
	probes := map[string]servicestatus.DependencyProbe{"database": servicestatus.SQLProbe(sqlDB), "redis": servicestatus.RedisProbe(rdb)}
	probes["mqtt"] = broker.Ping
	servicestatus.RegisterHealth(r, probes)
	webui.Register(r, "/v1", language, languageMessages)
	usrhandler.RegisterNavigation(r, navigation)
	cataloghttp.RegisterSite(r, site)
	catalog := boardcatalog.New(mysqlstore.NewBoardCatalogStore(sqlDB))
	cataloghttp.RegisterBoards(r, catalog)
	cataloghttp.RegisterBoardImages(r, filepath.Join(filepath.Dir(filepath.Dir(staticDir)), "var", "board-images"))
	userAuth := userauth.Session(cfg.JWTSecret, userStore, cache.UserRevocations{Client: rdb}, collector.RecordActiveUser)
	usrhandler.RegisterAccount(r, userAuth, service.NewAccountService(mysqlstore.NewAccountReader(sqlDB)))
	if err := registerServiceDiscovery(r, cfg.Discovery); err != nil {
		log.Fatalf("service discovery: %v", err)
	}
	if err := registerUserPages(r, staticDir); err != nil {
		log.Fatalf("user page entry unavailable: %v", err)
	}

	targets := []cleanupoutbox.Target{}
	if cfg.Ai.ServerURL != "" {
		targets = append(targets, cleanupoutbox.Target{Name: "ai", URL: strings.TrimRight(cfg.Ai.ServerURL, "/") + "/v1/ai/internal/unbind", InternalKey: cfg.Internal.Key})
	}
	if cfg.Voip.ServerURL != "" {
		targets = append(targets, cleanupoutbox.Target{Name: "voip", URL: strings.TrimRight(cfg.Voip.ServerURL, "/") + "/v1/voip/internal/unbind", InternalKey: cfg.Internal.Key})
	}
	if cfg.Call.ServerURL != "" {
		targets = append(targets, cleanupoutbox.Target{Name: "call", URL: strings.TrimRight(cfg.Call.ServerURL, "/") + "/v1/call/internal/unbind", InternalKey: cfg.Internal.Key})
	}
	if len(targets) > 0 && cfg.Internal.Key == "" {
		log.Fatal("config: internal.key must be set when cross-service cleanup URLs are configured")
	}
	outbox, err := cleanupoutbox.NewOutbox(mysqlstore.NewCleanupOutboxStore(sqlDB), targets)
	if err != nil {
		log.Fatalf("cleanup outbox: %v", err)
	}
	commands := newAdminUserCommands(rdb, userSvc.DeliverPasswordResetCode)
	mailStore := mysqlstore.NewResetMailStore(sqlDB)
	mailWorker := adminmail.NewWorker(mailStore, userSvc.DeliverPasswordResetCode)
	commandBacklog := queuehealth.New("admin_user_command", adminmail.CombinedBacklog{Durable: mailStore, Legacy: commands})
	// A cleanup backlog is reported as degraded status but must not fail
	// /health/ready: draining user-server would not help a stuck target.
	statusProbes := maps.Clone(probes)
	statusProbes["watch_revoke"] = revoker.Health
	statusProbes["analytics"] = collector.Health
	statusProbes["cleanup_outbox"] = outbox.Health
	statusProbes["admin_user_commands"] = commandBacklog.Health
	statusProbes["sms_queue"] = phoneAuth.QueueHealth
	guard, guardErr := requestguard.New(cfg.Server.RequestLimits)
	if guardErr != nil {
		log.Fatal(guardErr)
	}
	reporter, err := servicestatus.NewReporter(rdb, "user-server", statusProbes, dynamicClient.Revisions)
	if err != nil {
		log.Fatalf("service status: %v", err)
	}
	reporter.SetMetrics(servicestatus.MergeMetrics(revoker.Metrics, broker.Metrics, outbox.Metrics, commandBacklog.Metrics, guard.Metrics, collector.Metrics, phoneAuth.Metrics, servicestatus.PoolMetrics(sqlDB, rdb)))
	watch := devicewatch.New(mysqlstore.NewDeviceWatch(sqlDB))
	watch.RecordOpen = func(device string, owner bool) {
		role := "guest"
		if owner {
			role = "owner"
		}
		collector.Record(analytics.DeviceWatch, device, analytics.Dim{Key: "role", Val: role})
	}
	statusCtx, statusCancel := context.WithCancel(context.Background())
	collectorDone := make(chan struct{})
	go func() { defer close(collectorDone); collector.Run(statusCtx) }()
	workerCtx, stopWorkers := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	for _, run := range []func(context.Context){revoker.Run, outbox.Run, passwordResetMailQueue.Run, phoneAuth.Run, commands.run, mailWorker.Run, commandBacklog.Run, reporter.Run, func(ctx context.Context) { dynamicClient.Run(ctx, dynamicRefs) }} {
		workers.Add(1)
		go func(work func(context.Context)) {
			defer workers.Done()
			work(workerCtx)
		}(run)
	}

	cleanupTargets := cleanupoutbox.TargetNames(targets)
	usrhandler.NewServer(userSvc, bindSvc, profileSvc, presenceReader, userAuth, cleanupTargets).Register(r)
	usrhandler.RegisterForceUnbind(r, cfg.Internal.Key, bindSvc, cleanupTargets)
	usrhandler.RegisterDeviceShares(r, userAuth, shareSvc)
	controls := playercontrols.New(mysqlstore.NewPlayerControls(sqlDB), profileSvc)
	usrhandler.RegisterPlayerControls(r, userAuth, controls)
	usrhandler.RegisterDeviceWatch(r, userAuth, watch, bindSvc, profileSvc, controls)
	usrhandler.RegisterPhone(r, phoneAuth)

	addr := fmt.Sprintf(":%d", cfg.Server.HTTPPort)
	srv := &http.Server{
		Addr: addr, Handler: guard.Wrap(r),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       max(30*time.Second, guard.MaxTimeout()),
		WriteTimeout:      max(60*time.Second, guard.MaxTimeout()+5*time.Second),
		IdleTimeout:       90 * time.Second,
	}
	go func() {
		log.Printf("user-server listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	// Graceful shutdown: SIGINT/SIGTERM → drain HTTP → close MQTT → close Redis → close DB.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Printf("user-server shutting down")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("user-server shutdown: %v", err)
	}
	statusCancel()
	<-collectorDone
	stopWorkers()
	workers.Wait()
	broker.Close()
	if err := rdb.Close(); err != nil {
		log.Printf("user-server close redis: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		log.Printf("user-server close database: %v", err)
	}
	log.Printf("user-server stopped")
}

// Both the repository build and the installed service keep static next to the binary.
func findStaticDir() string {
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("resolve executable path: %v", err)
	}
	exeDir := filepath.Dir(exe)

	dir := filepath.Join(exeDir, "static")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		log.Fatalf("static directory not found: %s", dir)
	}
	return dir
}
