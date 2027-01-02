package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/analytics"
	"thing-connect/internal/cache"
	"thing-connect/internal/config"
	"thing-connect/internal/db"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/dynamicconfig"
	"thing-connect/internal/logging"
	"thing-connect/internal/mqttc"
	"thing-connect/internal/queuehealth"
	"thing-connect/internal/requestguard"
	"thing-connect/internal/servicestatus"
	mysqlstore "thing-connect/internal/store/mysql"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/userauth"
	"thing-connect/internal/voip"
	"thing-connect/voip-server/handler"
)

func main() {
	cfgPath := config.ParseFlags()
	cfg := config.Load(cfgPath)

	logging.Init(cfg.Log.Level, cfg.Log.Format)

	sqlDB, err := db.Open(cfg.Database)
	if err != nil {
		slog.Error("db open failed", "err", err)
		os.Exit(1)
	}
	if err := mysqlmigrate.RequireSchemaCurrent(sqlDB); err != nil {
		slog.Error("db schema check failed", "err", err)
		os.Exit(1)
	}

	rdb, err := cache.New(cfg.Redis)
	if err != nil {
		slog.Error("redis init failed", "err", err)
		os.Exit(1)
	}
	dynamicClient, err := dynamicconfig.New(cfg.Admin.ServerURL, cfg.Internal.Key, rdb)
	if err != nil {
		slog.Error("dynamic config init failed", "err", err)
		os.Exit(1)
	}
	startupConfigCtx, cancelStartupConfig := context.WithTimeout(context.Background(), 10*time.Second)
	mqttConfig, _, err := dynamicconfig.ResolveMQTT(startupConfigCtx, dynamicClient, "voip-server", cfg.MQTT)
	cancelStartupConfig()
	if err != nil {
		slog.Error("mqtt config invalid", "err", err)
		os.Exit(1)
	}
	broker, err := mqttc.New(mqttConfig, rdb)
	if err != nil {
		slog.Error("mqtt init failed", "err", err)
		os.Exit(1)
	}

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		slog.Error("invalid trusted proxies", "err", err)
		os.Exit(1)
	}
	r.Use(gin.Recovery(), logging.RequestID("voip"), logging.BodyLog(), gin.LoggerWithConfig(gin.LoggerConfig{
		Skip: func(c *gin.Context) bool { return logging.IsVoipNotificationPath(c.Request.URL.Path) },
	}))
	r.Use(userauth.EnforceState(mysqlstore.NewUserStore(sqlDB), cfg.JWTSecret))
	probes := map[string]servicestatus.DependencyProbe{"database": servicestatus.SQLProbe(sqlDB), "redis": servicestatus.RedisProbe(rdb), "mqtt": broker.Ping}
	servicestatus.RegisterHealth(r, probes)

	notifier := mqttc.NewVoipAuthNotifier(broker)
	roomStore := mysqlstore.NewVoipSharedRooms(sqlDB)
	voipHTTP := handler.NewServer(cfg, sqlDB, rdb, broker, deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(sqlDB)), voip.NewCleanup(mysqlstore.NewVoipCleanupStore(sqlDB), cache.NewVoipCallGuards(rdb), notifier), cache.WeChatRefreshGate(rdb), mysqlstore.NewVoipAuthorizations(sqlDB), roomStore, cache.NewVoipSharedCallAttempts(rdb))
	collector := analytics.New("voip-server", mysqlstore.NewAnalytics(sqlDB), cache.NewAnalyticsHLL(rdb))
	voipHTTP.RecordUsage = func(id, direction string) {
		collector.Record(analytics.VoIPCall, id, analytics.Dim{Key: "direction", Val: direction})
	}
	voipHTTP.Register(r)
	cancellationPolicy := cfg.Voip.ShareCancel
	dynamicClient, dynamicRefs, err := voipDynamicConfig(dynamicClient, cfg.Tirtc, &cancellationPolicy, voipHTTP)
	if err != nil {
		slog.Error("dynamic config init failed", "err", err)
		os.Exit(1)
	}
	statusCtx, statusCancel := context.WithCancel(context.Background())
	collectorDone := make(chan struct{})
	go func() { defer close(collectorDone); collector.Run(statusCtx) }()
	configCtx, cancelConfig := context.WithTimeout(context.Background(), 10*time.Second)
	if err := dynamicClient.ApplyInitial(configCtx, dynamicRefs); err != nil {
		cancelConfig()
		slog.Error("dynamic config load failed", "err", err)
		os.Exit(1)
	}
	cancelConfig()
	go dynamicClient.Run(statusCtx, dynamicRefs)
	guard, guardErr := requestguard.New(cfg.Server.RequestLimits)
	if guardErr != nil {
		slog.Error("request limits invalid", "err", guardErr)
		os.Exit(1)
	}
	recovery := voip.NewSharedRoomRecovery(roomStore, notifier)
	var schedule queuehealth.Source = roomStore
	var bounded *voip.CancellationRecovery
	if cancellationPolicy.Enabled {
		store := mysqlstore.NewVoipCancelSchedule(sqlDB)
		schedule = store
		bounded = voip.NewCancellationRecovery(store, cache.NewVoipCancellationPresence(rdb), notifier, cancellationPolicy)
	}
	backlog := queuehealth.NewWithMaxAge(voip.CancelMetricsPrefix, schedule, 2*time.Minute)
	statusProbes := make(map[string]servicestatus.DependencyProbe, len(probes)+1)
	for name, probe := range probes {
		statusProbes[name] = probe
	}
	statusProbes["share_call_cancel"] = backlog.Health
	if bounded != nil {
		statusProbes["share_call_cancel"] = func(ctx context.Context) error {
			return errors.Join(backlog.Health(ctx), bounded.Health(ctx))
		}
	}
	statusProbes["analytics"] = collector.Health
	reporter, err := servicestatus.NewReporter(rdb, "voip-server", statusProbes, dynamicClient.Revisions)
	if err != nil {
		slog.Error("service status init failed", "err", err)
		os.Exit(1)
	}
	metrics := []func() map[string]int64{broker.Metrics, guard.Metrics, backlog.Metrics, collector.Metrics, servicestatus.PoolMetrics(sqlDB, rdb)}
	if bounded != nil {
		metrics = append(metrics, bounded.Metrics)
	}
	reporter.SetMetrics(servicestatus.MergeMetrics(metrics...))
	go reporter.Run(statusCtx)
	recoveryDone := make(chan struct{})
	go func() {
		defer close(recoveryDone)
		if bounded == nil {
			recovery.Run(statusCtx)
			return
		}
		contactsDone := make(chan struct{})
		go func() { defer close(contactsDone); recovery.RunContacts(statusCtx) }()
		bounded.Run(statusCtx)
		<-contactsDone
	}()
	backlogDone := make(chan struct{})
	go func() { defer close(backlogDone); backlog.Run(statusCtx) }()

	addr := fmt.Sprintf(":%d", cfg.Server.HTTPPort)
	srv := &http.Server{
		Addr: addr, Handler: guard.Wrap(r),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       max(30*time.Second, guard.MaxTimeout()),
		WriteTimeout:      max(60*time.Second, guard.MaxTimeout()+5*time.Second),
		IdleTimeout:       90 * time.Second,
	}
	go func() {
		slog.Info("voip-server listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server run failed", "err", err)
			os.Exit(1)
		}
	}()

	// Graceful shutdown: SIGINT/SIGTERM → drain HTTP → close MQTT → close Redis → close DB.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("voip-server shutting down")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("voip-server shutdown", "err", err)
	}
	statusCancel()
	<-collectorDone
	<-recoveryDone
	<-backlogDone
	broker.Close()
	if err := rdb.Close(); err != nil {
		slog.Error("voip-server close redis", "err", err)
	}
	if err := sqlDB.Close(); err != nil {
		slog.Error("voip-server close database", "err", err)
	}
	slog.Info("voip-server stopped")
}
