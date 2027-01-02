package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	aihandler "thing-connect/ai-server/handler"
	aichatapi "thing-connect/ai-server/tirtcapi"
	"thing-connect/internal/adminclient"
	"thing-connect/internal/ai"
	"thing-connect/internal/ai/conversations"
	"thing-connect/internal/analytics"
	"thing-connect/internal/cache"
	"thing-connect/internal/config"
	"thing-connect/internal/db"
	"thing-connect/internal/dynamicconfig"
	"thing-connect/internal/logging"
	"thing-connect/internal/queuehealth"
	"thing-connect/internal/requestguard"
	"thing-connect/internal/servicestatus"
	mysqlstore "thing-connect/internal/store/mysql"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/tirtcapi"
	"thing-connect/internal/userauth"
	"thing-connect/internal/weblanguage"
	"thing-connect/internal/webui"
)

//go:embed ai-i18n.json
var languageMessages string

func tokenFetcher(baseURL, accessKeyID, appID, secretKeyID string) ai.TokenFetcher {
	client := &http.Client{Timeout: 10 * time.Second}
	return func(ctx context.Context, deviceID, roleID string) (string, string, int32, string, error) {
		return aichatapi.PostTokenAichat(ctx, client, baseURL, accessKeyID, appID, secretKeyID, deviceID, roleID)
	}
}

func main() {
	cfgPath := config.ParseFlags()
	cfg := config.Load(cfgPath)

	logging.Init(cfg.Log.Level, cfg.Log.Format)

	if cfg.TirtcAichat.DefaultRoleID == "" {
		cfg.TirtcAichat.DefaultRoleID = "fin63bby1og0"
	}

	// DB.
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

	deviceAccess := mysqlstore.NewDeviceAccess(sqlDB)
	roleStore := mysqlstore.NewRoleBindingStore(sqlDB)
	userRoleStore := mysqlstore.NewUserRoleStore(sqlDB)
	userResourceStore := mysqlstore.NewUserResourceStore(sqlDB)

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		log.Fatalf("trusted proxies: %v", err)
	}
	r.Use(gin.Recovery(), logging.RequestID("ai"), logging.BodyLog(), gin.Logger())
	r.Use(userauth.EnforceState(mysqlstore.NewUserStore(sqlDB), cfg.JWTSecret))
	probes := map[string]servicestatus.DependencyProbe{"database": servicestatus.SQLProbe(sqlDB), "redis": servicestatus.RedisProbe(rdb)}
	servicestatus.RegisterHealth(r, probes)
	webui.RedirectPage(r, "/v1/ai/agent", "/agent")

	// Device-facing AI chat credentials.
	collector := analytics.New("ai-server", mysqlstore.NewAnalytics(sqlDB), cache.NewAnalyticsHLL(rdb))
	tokens, err := ai.NewTokens(deviceAccess, roleStore, cache.NewAITokenCounter(rdb), cfg.TirtcAichat.DefaultRoleID,
		tokenFetcher(cfg.TirtcAichat.BaseURL, cfg.Tirtc.AccessKeyID, cfg.Tirtc.AppID, cfg.Tirtc.SecretKeyID),
		func(id string) { collector.Record(analytics.AITalk, id) })
	if err != nil {
		log.Fatal(err)
	}
	aihandler.NewServer(cfg.JWTSecret, tokens).Register(r)

	// Agent management (user-facing)
	rolesBaseURL := cfg.TirtcAichat.RolesBaseURL
	if rolesBaseURL == "" {
		rolesBaseURL = cfg.TirtcAichat.BaseURL
	}
	agentCfg := tirtcapi.AgentAPIConfig{
		BaseURL:     rolesBaseURL,
		AppID:       cfg.Tirtc.AppID,
		AccessKeyID: cfg.Tirtc.AccessKeyID,
		SecretKeyID: cfg.Tirtc.SecretKeyID,
	}
	agentClient := tirtcapi.NewAgentAPIClient(agentCfg, &http.Client{Timeout: 10 * time.Second})
	agentHTTP := aihandler.NewAgentHandler(agentClient, roleStore, userRoleStore, userResourceStore, cfg.TirtcAichat.DefaultRoleID, cfg.Internal.Key, cfg.TirtcAichat.ResourceQuota, cfg.TirtcAichat.DefaultResources)
	roleCloud := tirtcapi.NewRoleCloudProvider(agentClient)
	roleLifecycleStore := mysqlstore.NewRoleLifecycleStore(sqlDB)
	roleLifecycle := ai.NewRoles(roleLifecycleStore, roleCloud.Snapshot)
	agentHTTP.SetRoles(roleLifecycle)
	agentHTTP.SetDeviceRoleSummary(ai.NewDeviceRoleSummary(deviceAccess))
	agentHTTP.SetRoleFileStore(roleLifecycleStore)
	roleTypes, err := adminclient.NewRoleTypes(cfg.Admin.ServerURL, cfg.Internal.Key)
	if err != nil {
		log.Fatalf("role types: %v", err)
	}
	agentHTTP.SetRoleTypes(roleTypes)
	agentHTTP.Register(r, cfg.JWTSecret)
	aihandler.RegisterConversations(r, cfg.JWTSecret, conversations.New(deviceAccess, roleCloud.ConversationSnapshot, cfg.JWTSecret))
	dynamicClient, dynamicRefs, err := aiDynamicConfig(cfg, rdb, tokens, agentHTTP, roleCloud)
	if err != nil {
		log.Fatalf("dynamic config: %v", err)
	}
	language, err := weblanguage.New(cfg.Web.Language)
	if err != nil {
		log.Fatalf("web language: %v", err)
	}
	dynamicRefs = append(dynamicRefs, dynamicconfig.Ref{Namespace: "ai-server", Key: "web.language", Apply: func(snapshot dynamicconfig.Snapshot) error { return language.Apply(snapshot.Value, snapshot.Revision) }})
	statusCtx, statusCancel := context.WithCancel(context.Background())
	collectorDone := make(chan struct{})
	go func() { defer close(collectorDone); collector.Run(statusCtx) }()
	configCtx, cancelConfig := context.WithTimeout(context.Background(), 10*time.Second)
	if err := dynamicClient.ApplyInitial(configCtx, dynamicRefs); err != nil {
		cancelConfig()
		log.Fatalf("dynamic config: %v", err)
	}
	cancelConfig()
	webui.Register(r, "/v1/ai", language, languageMessages)
	roleWorkerDone := make(chan struct{})
	go func() { defer close(roleWorkerDone); roleLifecycle.Run(statusCtx) }()
	go dynamicClient.Run(statusCtx, dynamicRefs)
	backlog := queuehealth.New("ai_cloud", mysqlstore.NewAICloudBacklog(sqlDB))
	statusProbes := make(map[string]servicestatus.DependencyProbe, len(probes)+1)
	for name, probe := range probes {
		statusProbes[name] = probe
	}
	statusProbes["ai_cloud_outbox"] = backlog.Health
	guard, guardErr := requestguard.New(cfg.Server.RequestLimits)
	if guardErr != nil {
		log.Fatal(guardErr)
	}
	statusProbes["analytics"] = collector.Health
	reporter, err := servicestatus.NewReporter(rdb, "ai-server", statusProbes, dynamicClient.Revisions)
	if err != nil {
		log.Fatalf("service status: %v", err)
	}
	reporter.SetMetrics(servicestatus.MergeMetrics(backlog.Metrics, guard.Metrics, collector.Metrics, servicestatus.PoolMetrics(sqlDB, rdb)))
	backlogDone := make(chan struct{})
	go func() { defer close(backlogDone); backlog.Run(statusCtx) }()
	go reporter.Run(statusCtx)

	addr := fmt.Sprintf(":%d", cfg.Server.HTTPPort)
	srv := &http.Server{
		Addr: addr, Handler: guard.Wrap(r),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       max(30*time.Second, guard.MaxTimeout()),
		WriteTimeout:      max(60*time.Second, guard.MaxTimeout()+5*time.Second),
		IdleTimeout:       90 * time.Second,
	}
	go func() {
		log.Printf("ai-server listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	// Graceful shutdown: SIGINT/SIGTERM → drain HTTP → close DB.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Printf("ai-server shutting down")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("ai-server shutdown: %v", err)
	}
	statusCancel()
	<-collectorDone
	<-backlogDone
	<-roleWorkerDone
	if err := rdb.Close(); err != nil {
		log.Printf("ai-server close redis: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		log.Printf("ai-server close database: %v", err)
	}
	log.Printf("ai-server stopped")
}
