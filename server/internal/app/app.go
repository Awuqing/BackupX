package app

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"sync"
	"time"

	"backupx/server/internal/backup"
	backupretention "backupx/server/internal/backup/retention"
	"backupx/server/internal/config"
	"backupx/server/internal/database"
	aphttp "backupx/server/internal/http"
	"backupx/server/internal/lifecycle"
	"backupx/server/internal/logger"
	"backupx/server/internal/metrics"
	"backupx/server/internal/notify"
	"backupx/server/internal/repository"
	"backupx/server/internal/scheduler"
	"backupx/server/internal/security"
	"backupx/server/internal/service"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type Application struct {
	cfg        config.Config
	version    string
	logger     *zap.Logger
	db         *gorm.DB
	httpServer *stdhttp.Server
	scheduler  *scheduler.Service
	background *lifecycle.Supervisor

	shutdownMu sync.Mutex
	closeOnce  sync.Once
}

func New(ctx context.Context, cfg config.Config, version string) (*Application, error) {
	appLogger, err := logger.New(cfg.Log)
	if err != nil {
		return nil, fmt.Errorf("init logger: %w", err)
	}

	db, err := database.Open(cfg.Database, appLogger)
	if err != nil {
		return nil, fmt.Errorf("init database: %w", err)
	}

	userRepo := repository.NewUserRepository(db)
	systemConfigRepo := repository.NewSystemConfigRepository(db)
	storageTargetRepo := repository.NewStorageTargetRepository(db)
	backupTaskRepo := repository.NewBackupTaskRepository(db)
	backupRecordRepo := repository.NewBackupRecordRepository(db)
	notificationRepo := repository.NewNotificationRepository(db)
	oauthSessionRepo := repository.NewOAuthSessionRepository(db)
	resolvedSecurity, err := service.ResolveSecurity(ctx, cfg.Security, systemConfigRepo)
	if err != nil {
		resolveErr := fmt.Errorf("resolve security config: %w", err)
		if sqlDB, handleErr := db.DB(); handleErr != nil {
			resolveErr = errors.Join(resolveErr, fmt.Errorf("get database handle for cleanup: %w", handleErr))
		} else if closeErr := sqlDB.Close(); closeErr != nil {
			resolveErr = errors.Join(resolveErr, fmt.Errorf("close database after bootstrap failure: %w", closeErr))
		}
		return nil, resolveErr
	}
	background := lifecycle.NewSupervisor(ctx)

	jwtManager := security.NewJWTManager(resolvedSecurity.JWTSecret, config.MustJWTDuration(cfg.Security))
	rateLimiter := security.NewLoginRateLimiter(5, time.Minute)
	configCipher := codec.NewConfigCipher(resolvedSecurity.EncryptionKey)
	authService := service.NewAuthService(userRepo, systemConfigRepo, jwtManager, rateLimiter, configCipher)
	systemService := service.NewSystemService(cfg, version, time.Now().UTC())
	storageRegistry := storageRclone.NewDefaultRegistry()
	storageTargetService := service.NewStorageTargetService(storageTargetRepo, oauthSessionRepo, storageRegistry, configCipher)
	storageTargetService.SetBackgroundRunner(background)
	storageTargetService.SetBackupTaskRepository(backupTaskRepo)
	storageTargetService.SetBackupRecordRepository(backupRecordRepo)
	backupTaskService := service.NewBackupTaskService(backupTaskRepo, storageTargetRepo, configCipher)
	// nodeRepo 在下方 Cluster 节点管理区块才实例化，这里延后注入
	backupRunnerRegistry := backup.NewDefaultRegistry()
	logHub := backup.NewLogHub()
	retentionService := backupretention.NewService(backupRecordRepo, configCipher.Key())
	notifyRegistry := notify.NewRegistry(notify.NewEmailNotifier(), notify.NewWebhookNotifier(), notify.NewTelegramNotifier())
	notificationService := service.NewNotificationService(notificationRepo, notifyRegistry, configCipher)
	eventBroadcaster := service.NewEventBroadcaster()
	notificationService.SetBroadcaster(eventBroadcaster)
	authService.SetNotificationService(notificationService)
	// 初始化 rclone 传输配置（重试 + 带宽限制）
	rcloneCtx := storageRclone.ConfiguredContext(ctx, storageRclone.TransferConfig{
		LowLevelRetries: cfg.Backup.Retries,
		BandwidthLimit:  cfg.Backup.BandwidthLimit,
	})
	storageRclone.StartAccounting(rcloneCtx)

	backupExecutionService := service.NewBackupExecutionService(backupTaskRepo, backupRecordRepo, storageTargetRepo, storageRegistry, backupRunnerRegistry, logHub, retentionService, configCipher, notificationService, cfg.Backup.TempDir, cfg.Backup.MaxConcurrent, cfg.Backup.Retries, cfg.Backup.BandwidthLimit)
	backupExecutionService.SetBackgroundRunner(background)
	backupTaskService.SetExecutionService(backupExecutionService)
	backupExecutionService.SetLogger(appLogger)
	backupExecutionService.SetBroadcaster(eventBroadcaster)
	schedulerService := scheduler.NewService(backupTaskRepo, backupExecutionService, appLogger)
	backupTaskService.SetScheduler(schedulerService)
	// 审计日志注入延迟到 auditService 创建后（见下方）
	backupRecordService := service.NewBackupRecordService(backupRecordRepo, backupExecutionService, logHub)
	// 恢复服务：使用独立 LogHub 避免恢复记录与备份记录 ID 命名空间冲突
	restoreRecordRepo := repository.NewRestoreRecordRepository(db)
	restoreLogHub := backup.NewLogHub()
	dashboardService := service.NewDashboardService(backupTaskRepo, backupRecordRepo, storageTargetRepo)
	dashboardService.SetBackgroundRunner(background)
	reportService := service.NewReportService(backupTaskRepo)
	settingsService := service.NewSettingsService(systemConfigRepo, configCipher)

	// Audit
	auditLogRepo := repository.NewAuditLogRepository(db)
	auditService := service.NewAuditService(auditLogRepo)
	auditService.SetLogger(appLogger)
	auditService.SetBackgroundRunner(background)
	authService.SetAuditService(auditService)
	schedulerService.SetAuditRecorder(auditService)
	// 审计日志外输：启动时用当前 settings 初始化 webhook，后续前端修改立即生效
	if err := settingsService.SetAuditWebhookConfigurer(ctx, auditService); err != nil {
		appLogger.Warn("failed to load audit webhook settings", zap.Error(err))
	}
	// 审计日志保留期清理：每 6h 读取 audit_retention_days 设置并清理超期日志（0/缺省=永久保留）
	auditService.StartRetentionMonitor(ctx, systemConfigRepo, 6*time.Hour)

	// Database discovery（集群依赖在 agentService 创建后注入）
	databaseDiscoveryService := service.NewDatabaseDiscoveryService(backup.NewOSCommandExecutor())

	// Cluster: Node management
	nodeRepo := repository.NewNodeRepository(db)
	backupTaskService.SetNodeRepository(nodeRepo)
	schedulerService.SetNodeRepository(nodeRepo)
	nodeService := service.NewNodeService(nodeRepo, version)
	nodeService.SetBackgroundRunner(background)
	nodeService.SetTaskRepository(backupTaskRepo)
	if err := nodeService.EnsureLocalNode(ctx); err != nil {
		appLogger.Warn("failed to ensure local node", zap.Error(err))
	}
	// 启动离线检测：每 15s 扫描一次，超过 45s 未心跳的远程节点标记为离线
	nodeService.StartOfflineMonitor(ctx, 15*time.Second)

	// Agent 协议服务：命令队列 + 任务下发 + 记录上报
	agentCmdRepo := repository.NewAgentCommandRepository(db)
	nodeService.SetAgentCommandRepository(agentCmdRepo)
	agentService := service.NewAgentService(nodeRepo, backupTaskRepo, backupRecordRepo, storageTargetRepo, agentCmdRepo, configCipher, storageRegistry)
	agentService.SetLogger(appLogger)
	agentService.SetBackgroundRunner(background)
	agentService.SetRestoreRepository(restoreRecordRepo)
	agentService.SetBroadcaster(eventBroadcaster)
	agentService.SetBackupLogHub(logHub)

	// 一键部署：install token service + 后台 GC
	installTokenRepo := repository.NewAgentInstallTokenRepository(db)
	installTokenService := service.NewInstallTokenService(installTokenRepo, nodeRepo)
	installTokenService.SetBackgroundRunner(background)
	installTokenService.StartGC(ctx, time.Hour)

	// 把 Agent 下发能力注入到备份执行服务，实现多节点路由
	backupExecutionService.SetClusterDependencies(nodeRepo, agentService)
	// 启用远程目录浏览：NodeService 通过 AgentService 做同步 RPC
	nodeService.SetAgentRPC(agentService)
	// 启用远程数据库发现：远程节点任务配置时 DatabasePicker 拿到的是节点视角的 DB 列表
	databaseDiscoveryService.SetClusterDependencies(nodeRepo, agentService)

	// 恢复服务：集群感知（本地/远程路由），依赖 agentService 入队
	replicationRecordRepo := repository.NewReplicationRecordRepository(db)
	restoreService := service.NewRestoreService(
		restoreRecordRepo,
		backupRecordRepo,
		replicationRecordRepo,
		backupTaskRepo,
		storageTargetRepo,
		nodeRepo,
		storageRegistry,
		backupRunnerRegistry,
		restoreLogHub,
		configCipher,
		agentService,
		cfg.Backup.TempDir,
		cfg.Backup.MaxConcurrent,
	)
	restoreService.SetBackgroundRunner(background)

	// 验证服务：定期校验备份可恢复性（企业合规刚需）
	verificationRecordRepo := repository.NewVerificationRecordRepository(db)
	verifyLogHub := backup.NewLogHub()
	verificationService := service.NewVerificationService(
		verificationRecordRepo,
		backupRecordRepo,
		backupTaskRepo,
		storageTargetRepo,
		nodeRepo,
		storageRegistry,
		verifyLogHub,
		configCipher,
		cfg.Backup.TempDir,
		cfg.Backup.MaxConcurrent,
	)
	verificationService.SetBackgroundRunner(background)
	verificationService.SetBroadcaster(eventBroadcaster)
	// 验证失败通知：通过 NotificationService 的事件总线派发 verify_failed
	verificationService.SetNotifier(service.NewVerificationEventNotifier(notificationService))
	// 恢复完成/失败事件派发（restore_success / restore_failed）
	restoreService.SetEventDispatcher(notificationService)
	// 调度器接入验证演练 cron
	schedulerService.SetVerifyRunner(verificationService)

	// 用户管理与 API Key 服务（企业级 RBAC）
	userService := service.NewUserService(userRepo)
	apiKeyRepo := repository.NewApiKeyRepository(db)
	apiKeyService := service.NewApiKeyService(apiKeyRepo)

	// SLA 后台扫描：每 15 分钟扫描违约任务，同任务 6 小时内不重复派发
	dashboardService.StartSLAMonitor(ctx, notificationService, 15*time.Minute, 6*time.Hour)
	// 存储目标健康扫描：每 5 分钟测试启用目标，掉线即告警
	storageTargetService.StartHealthMonitor(ctx, notificationService, 5*time.Minute)

	// 备份复制服务（3-2-1 规则核心）
	replicationService := service.NewReplicationService(
		replicationRecordRepo, backupRecordRepo, storageTargetRepo,
		nodeRepo, storageRegistry, configCipher,
		cfg.Backup.TempDir, cfg.Backup.MaxConcurrent,
	)
	replicationService.SetLogger(appLogger)
	replicationService.SetBackgroundRunner(background)
	replicationService.SetBroadcaster(eventBroadcaster)
	replicationService.SetEventDispatcher(notificationService)
	backupExecutionService.SetReplicationTrigger(replicationService)
	// 备份成功后触发下游依赖任务（任务依赖链工作流）
	backupExecutionService.SetDependentsResolver(backupTaskService)
	agentService.SetBackupSuccessHandler(backupExecutionService.AfterBackupSuccess)

	// 任务模板（批量创建）
	taskTemplateRepo := repository.NewTaskTemplateRepository(db)
	taskTemplateService := service.NewTaskTemplateService(taskTemplateRepo, backupTaskService)

	// 任务配置导入/导出（JSON，集群迁移 & 灾备）
	taskExportService := service.NewTaskExportService(backupTaskService, backupTaskRepo, storageTargetRepo, nodeRepo)

	// 全局搜索（跨任务/存储/节点/最近记录）
	searchService := service.NewSearchService(backupTaskRepo, backupRecordRepo, storageTargetRepo, nodeRepo)

	// 集群版本监控：每 30 分钟扫描，节点 24 小时内只告警一次
	clusterVersionMonitor := service.NewClusterVersionMonitor(nodeRepo, version)
	clusterVersionMonitor.SetEventDispatcher(notificationService)
	clusterVersionMonitor.SetBackgroundRunner(background)
	clusterVersionMonitor.Start(ctx, 30*time.Minute, 24*time.Hour)

	// Dashboard 集群概览依赖注入
	dashboardService.SetClusterDependencies(nodeRepo, version)

	// Prometheus 指标采集：Counter/Histogram 由业务服务实时写入；
	// Gauge 类（存储用量、节点在线、SLA 违约）由 Collector 每 30s 异步刷新，
	// 避免 /metrics 请求路径做慢 IO。
	appMetrics := metrics.New(version)
	backupExecutionService.SetMetrics(appMetrics)
	restoreService.SetMetrics(appMetrics)
	verificationService.SetMetrics(appMetrics)
	replicationService.SetMetrics(appMetrics)
	agentService.SetRestoreCompletionHandler(restoreService.FinishAgentRestore)
	agentService.StartCommandTimeoutMonitor(ctx, 30*time.Second, 10*time.Minute)
	metricsCollector := metrics.NewCollector(
		appMetrics,
		metrics.NewRepoSource(storageTargetRepo, backupRecordRepo, nodeRepo, backupTaskRepo, agentCmdRepo),
		30*time.Second,
	)
	metricsCollector.SetBackgroundRunner(background)
	metricsCollector.Start(ctx)

	router := aphttp.NewRouter(aphttp.RouterDependencies{
		Context:                  ctx,
		Config:                   cfg,
		Version:                  version,
		Logger:                   appLogger,
		AuthService:              authService,
		SystemService:            systemService,
		StorageTargetService:     storageTargetService,
		BackupTaskService:        backupTaskService,
		BackupExecutionService:   backupExecutionService,
		BackupRecordService:      backupRecordService,
		RestoreService:           restoreService,
		VerificationService:      verificationService,
		ReplicationService:       replicationService,
		TaskTemplateService:      taskTemplateService,
		TaskExportService:        taskExportService,
		SearchService:            searchService,
		EventBroadcaster:         eventBroadcaster,
		UserService:              userService,
		ApiKeyService:            apiKeyService,
		NotificationService:      notificationService,
		DashboardService:         dashboardService,
		ReportService:            reportService,
		SettingsService:          settingsService,
		NodeService:              nodeService,
		AgentService:             agentService,
		DatabaseDiscoveryService: databaseDiscoveryService,
		AuditService:             auditService,
		JWTManager:               jwtManager,
		UserRepository:           userRepo,
		SystemConfigRepo:         systemConfigRepo,
		InstallTokenService:      installTokenService,
		MasterExternalURL:        cfg.Server.ExternalURL,
		DB:                       db,
		Metrics:                  appMetrics,
	})

	httpServer := &stdhttp.Server{
		Addr:              cfg.Address(),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	return &Application{
		cfg:        cfg,
		version:    version,
		logger:     appLogger,
		db:         db,
		httpServer: httpServer,
		scheduler:  schedulerService,
		background: background,
	}, nil
}

func (a *Application) Run(ctx context.Context) error {
	if a.scheduler != nil {
		runCtx := ctx
		if a.background != nil {
			runCtx = a.background.Context()
		}
		if err := a.scheduler.Start(runCtx); err != nil {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			shutdownErr := a.Shutdown(shutdownCtx)
			return errors.Join(fmt.Errorf("start scheduler: %w", err), shutdownErr)
		}
	}
	errCh := make(chan error, 1)
	go func() {
		a.logger.Info("http server listening", zap.String("addr", a.cfg.Address()), zap.String("version", a.version))
		if err := a.httpServer.ListenAndServe(); err != nil && !errors.Is(err, stdhttp.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		a.logger.Info("shutdown signal received")
		return a.Shutdown(shutdownCtx)
	case err := <-errCh:
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		shutdownErr := a.Shutdown(shutdownCtx)
		if err != nil {
			return errors.Join(fmt.Errorf("serve http: %w", err), shutdownErr)
		}
		return shutdownErr
	}
}

// Shutdown stops new scheduled and HTTP work before canceling and waiting for
// application-owned background tasks. Every phase is attempted even if an
// earlier phase fails, so a timeout cannot leave workers detached.
func (a *Application) Shutdown(ctx context.Context) error {
	if a == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	var shutdownErrors []error
	if a.scheduler != nil {
		if err := a.scheduler.Stop(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("stop scheduler: %w", err))
		}
	}
	if a.httpServer != nil {
		if err := a.httpServer.Shutdown(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("shutdown http server: %w", err))
		}
	}
	if a.background != nil {
		if err := a.background.Shutdown(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("stop background tasks: %w", err))
		}
	}
	return errors.Join(shutdownErrors...)
}

func (a *Application) Close() {
	if a == nil {
		return
	}
	a.closeOnce.Do(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.Shutdown(shutdownCtx); err != nil && a.logger != nil {
			a.logger.Warn("application cleanup incomplete", zap.Error(err))
		}
		if a.db != nil {
			if sqlDB, err := a.db.DB(); err != nil {
				if a.logger != nil {
					a.logger.Warn("get database handle for close failed", zap.Error(err))
				}
			} else if err := sqlDB.Close(); err != nil && a.logger != nil {
				a.logger.Warn("close database failed", zap.Error(err))
			}
		}
		if a.logger != nil {
			if err := a.logger.Sync(); err != nil {
				a.logger.Warn("flush logger failed", zap.Error(err))
			}
		}
	})
}

func (a *Application) Logger() *zap.Logger {
	return a.logger
}

func ErrorField(err error) zap.Field {
	return zap.Error(err)
}
