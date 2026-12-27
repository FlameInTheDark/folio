package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"

	"github.com/FlameInTheDark/folio/cmd/folio/config"
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	adminhandler "github.com/FlameInTheDark/folio/internal/api/handlers/admin"
	calendarhandler "github.com/FlameInTheDark/folio/internal/api/handlers/calendar"
	chathandler "github.com/FlameInTheDark/folio/internal/api/handlers/chat"
	"github.com/FlameInTheDark/folio/internal/api/handlers/files"
	"github.com/FlameInTheDark/folio/internal/api/handlers/nodes"
	notificationhandler "github.com/FlameInTheDark/folio/internal/api/handlers/notifications"
	searchhandler "github.com/FlameInTheDark/folio/internal/api/handlers/search"
	"github.com/FlameInTheDark/folio/internal/api/handlers/users"
	webdavhandler "github.com/FlameInTheDark/folio/internal/api/handlers/webdav"
	wopihandler "github.com/FlameInTheDark/folio/internal/api/handlers/wopi"
	"github.com/FlameInTheDark/folio/internal/cache"
	caldav "github.com/FlameInTheDark/folio/internal/caldav"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	"github.com/FlameInTheDark/folio/internal/database"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	"github.com/FlameInTheDark/folio/internal/maintenance"
	"github.com/FlameInTheDark/folio/internal/metadata"
	notificationservice "github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/FlameInTheDark/folio/internal/queue/keydb"
	"github.com/FlameInTheDark/folio/internal/search/indexer"
	searchopensearch "github.com/FlameInTheDark/folio/internal/search/opensearch"
	"github.com/FlameInTheDark/folio/internal/storage/s3"
	"github.com/FlameInTheDark/folio/internal/vector"
	"github.com/FlameInTheDark/folio/internal/vector/qdrant"
	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
	wopisvc "github.com/FlameInTheDark/folio/internal/wopi"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("unable to load config", slog.String("error", err.Error()))
		os.Exit(1)
	}

	db, err := database.NewDatabase(ctx, cfg.Database.DSN())
	if err != nil {
		slog.Error("database connection error", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer db.Close()

	if promoted, err := db.Users.PromoteFirstUserIfNoAdmin(ctx); err != nil {
		slog.Warn("unable to bootstrap system administrator", slog.String("error", err.Error()))
	} else if promoted > 0 {
		slog.Info("promoted first user to system administrator")
	}

	node, err := snowflake.NewNode(1)
	if err != nil {
		slog.Error("id node creation error", slog.String("error", err.Error()))
		return
	}

	storage, err := s3.NewS3Storage(ctx, s3.S3Auth{
		Endpoint:  cfg.S3.Endpoint,
		AccessKey: cfg.S3.AccessKey,
		SecretKey: cfg.S3.SecretKey,
		Bucket:    cfg.S3.Bucket,
		Region:    cfg.S3.Region,
	})
	if err != nil {
		slog.Error("s3 connection error", slog.String("error", err.Error()))
		return
	}

	searchEngine, err := searchopensearch.New(ctx, searchopensearch.Config{
		URL:      cfg.Search.URL,
		Index:    cfg.Search.Index,
		Username: cfg.Search.Username,
		Password: cfg.Search.Password,
	})
	if err != nil {
		slog.Error("opensearch connection error", slog.String("error", err.Error()))
		return
	}
	defer func() { _ = searchEngine.Close() }()

	taskQueue, err := keydb.New(ctx, keydb.Config{
		Address:  cfg.KeyDB.Address,
		Password: cfg.KeyDB.Password,
		DB:       cfg.KeyDB.DB,
		Key:      "folio:search:index",
	})
	if err != nil {
		slog.Error("keydb connection error", slog.String("error", err.Error()))
		return
	}
	defer func() { _ = taskQueue.Close() }()

	ingestQueue, err := keydb.New(ctx, keydb.Config{
		Address:  cfg.KeyDB.Address,
		Password: cfg.KeyDB.Password,
		DB:       cfg.KeyDB.DB,
		Key:      "folio:ingest",
	})
	if err != nil {
		slog.Error("ingest queue connection error", slog.String("error", err.Error()))
		return
	}
	defer func() { _ = ingestQueue.Close() }()

	metadataQueue, err := keydb.New(ctx, keydb.Config{
		Address:  cfg.KeyDB.Address,
		Password: cfg.KeyDB.Password,
		DB:       cfg.KeyDB.DB,
		Key:      "folio:metadata",
	})
	if err != nil {
		slog.Error("metadata queue connection error", slog.String("error", err.Error()))
		return
	}
	defer func() { _ = metadataQueue.Close() }()

	cacheStore, cacheErr := cache.New(ctx, cfg.KeyDB.Address, cfg.KeyDB.Password, cfg.KeyDB.DB)
	if cacheErr != nil {
		slog.Warn("cache unavailable; continuing without caching", slog.String("error", cacheErr.Error()))
		cacheStore = nil
	} else {
		defer func() { _ = cacheStore.Close() }()
	}

	metadataService := metadata.NewService(db.Pool, storage, metadataQueue, node, metadata.Config{
		MaxFileBytes:    cfg.Metadata.MaxFileBytes,
		Concurrency:     cfg.Metadata.Concurrency,
		PollInterval:    time.Duration(cfg.Metadata.PollIntervalSeconds) * time.Second,
		ExifToolTimeout: time.Duration(cfg.Metadata.ExifToolTimeoutSeconds) * time.Second,
		FFprobeTimeout:  time.Duration(cfg.Metadata.FFprobeTimeoutSeconds) * time.Second,
		PDFTimeout:      time.Duration(cfg.Metadata.PDFTimeoutSeconds) * time.Second,
		OverallTimeout:  time.Duration(cfg.Metadata.OverallTimeoutSeconds) * time.Second,
		MaxTags:         cfg.Metadata.MaxTags,
		MaxJSONBytes:    cfg.Metadata.MaxJSONBytes,
		TempDir:         cfg.Metadata.TempDir,
	})
	metadataService.SetCache(cacheStore)
	go metadata.NewWorker(metadataService).Run(ctx)

	indexerService := indexer.New(db.Pool, storage, searchEngine, taskQueue)
	indexerService.SetCache(cacheStore)
	go indexerService.Run(ctx)

	var vectors vector.Storage
	qdrantConfig := qdrant.Config{
		Host:                cfg.Qdrant.Host,
		Port:                cfg.Qdrant.Port,
		APIKey:              cfg.Qdrant.APIKey,
		UseTLS:              cfg.Qdrant.UseTLS,
		Collection:          cfg.Qdrant.Collection,
		EmbeddingDimensions: cfg.Qdrant.EmbeddingDimensions,
		UpsertBatch:         cfg.Qdrant.UpsertBatch,
		SearchTopK:          uint64(cfg.Qdrant.SearchTopK),
	}
	for attempt := 0; attempt < 10; attempt++ {
		vectorStorage, err := qdrant.NewStorage(ctx, qdrantConfig)
		if err == nil {
			vectors = vectorStorage
			break
		}
		if attempt == 9 {
			slog.Warn("qdrant unavailable; AI search and file embedding disabled", slog.String("error", err.Error()))
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}

	adminService := adminservice.NewService(db.Pool, node, adminservice.Config{
		PublicURL:           cfg.Server.PublicURL,
		EncryptionKey:       cfg.EncryptionKey,
		OllamaHost:          cfg.Ollama.Host,
		OllamaTimeout:       time.Duration(cfg.Ollama.TimeoutSeconds) * time.Second,
		OllamaMaxConcurrent: cfg.Ollama.MaxConcurrent,
		Defaults: adminservice.Defaults{
			ChatModel:           cfg.Ollama.TextModel,
			EmbeddingModel:      cfg.Ollama.Embedding,
			EmbeddingDimensions: cfg.Ollama.EmbeddingDimensions,
			MinScore:            cfg.AISearch.MinScore,
			ScoreRatio:          cfg.AISearch.ScoreRatio,
		},
		SMTP: adminservice.SMTPConfig{
			Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Username: cfg.SMTP.Username,
			Password: cfg.SMTP.Password, FromAddress: cfg.SMTP.FromAddress, FromName: cfg.SMTP.FromName,
		},
	})
	if err := adminService.Initialize(ctx); err != nil {
		slog.Error("unable to initialize admin service", slog.String("error", err.Error()))
		os.Exit(1)
	}
	adminService.SetCache(cacheStore)

	wopiTTL := time.Duration(cfg.WOPI.TokenTTLSeconds) * time.Second
	if wopiTTL <= 0 {
		wopiTTL = time.Hour
	}
	wopiService := wopisvc.NewService(wopisvc.Config{
		EditorInternalURL: cfg.WOPI.EditorInternalURL,
		EditorPublicURL:   cfg.WOPI.EditorPublicURL,
		BaseURL:           cfg.WOPI.BaseURL,
		TokenSecret:       cfg.WOPI.TokenSecret,
		TokenTTL:          wopiTTL,
		PublicURL:         cfg.Server.PublicURL,
	})

	searchService := filesearch.New(db.Pool, nil, vectors, cfg.AISearch.MinScore, cfg.AISearch.ScoreRatio)
	searchService.SetCache(cacheStore)
	calendarService := calendarservice.New(db.Pool, node)
	calendarService.SetCache(cacheStore)
	notificationService := notificationservice.NewService(db.Pool, node)
	notificationService.SetCache(cacheStore)
	chatTimeout := time.Duration(cfg.Chat.RequestTimeoutSeconds) * time.Second
	if chatTimeout <= 0 {
		chatTimeout = 5 * time.Minute
	}
	aiRuntime, err := adminservice.NewRuntime(ctx, adminService, adminservice.RuntimeDeps{
		Pool:          db.Pool,
		Node:          node,
		Search:        searchService,
		SearchEngine:  searchEngine,
		Storage:       storage,
		Vectors:       vectors,
		Calendar:      calendarService,
		IngestQueue:   ingestQueue,
		SearchQueue:   taskQueue,
		Notifications: notificationService,
		ChatConfig: chatservice.Config{
			MaxToolRounds:    cfg.Chat.MaxToolRounds,
			HistoryTurns:     cfg.Chat.HistoryTurns,
			HistoryChars:     cfg.Chat.HistoryChars,
			MaxQuestionChars: cfg.Chat.MaxQuestionChars,
			RequestTimeout:   chatTimeout,
			Temperature:      cfg.Chat.Temperature,
			MaxOutputTokens:  cfg.Chat.MaxOutputTokens,
			NumCtx:           cfg.Chat.NumCtx,
			MaxConcurrent:    cfg.Ollama.ChatMaxConcurrent,
		},
		ChatPluginTimeout:       cfg.Chat.RequestTimeoutSeconds,
		EmbeddingTimeout:        time.Duration(cfg.Ollama.TimeoutSeconds) * time.Second,
		MaxEmbeddingConcurrent:  cfg.Ollama.MaxConcurrent,
		InitialVectorDimensions: cfg.Qdrant.EmbeddingDimensions,
	})
	if err != nil {
		slog.Error("unable to initialize AI runtime", slog.String("error", err.Error()))
		os.Exit(1)
	}
	adminService.InjectRuntime(aiRuntime)
	aiRuntime.Ingester().SetCache(cacheStore)
	aiRuntime.Chat().SetCache(cacheStore)
	go aiRuntime.Ingester().Run(ctx)

	chatService := aiRuntime.Chat()
	recoverCtx, recoverCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := chatService.RecoverInterrupted(recoverCtx); err != nil {
		slog.Warn("unable to recover interrupted chat turns", slog.String("error", err.Error()))
	}
	recoverCancel()

	kratos := auth.NewKratosClient(cfg.Auth.KratosPublicURI)
	kratosAdmin := auth.NewKratosAdminClient(cfg.Auth.KratosAdminURI)
	kratosCallback := auth.NewKratosHook(db.Pool, node, cfg.Auth.KratosWebhookSecret, adminService, kratosAdmin)

	maint := maintenance.New(db.Pool, adminService, storage, taskQueue, ingestQueue)
	maint.SetNotifications(notificationService)
	go maint.Run(ctx)
	go notificationservice.NewScheduler(notificationService, calendarService).Run(ctx)

	driveService := drive.New(db.Pool, storage, taskQueue, ingestQueue, node, adminService)
	driveService.SetCache(cacheStore)
	driveService.SetMetadataQueue(metadataQueue)
	webdavHandler := webdavsvc.NewHandler(db.Pool, driveService, adminService, node)
	webdavHandler.Credentials().SetCache(cacheStore)
	caldavHandler := caldav.NewHandler(calendarService, adminService, webdavHandler.Credentials())
	davMux := http.NewServeMux()
	davMux.Handle("/caldav", caldavHandler)
	davMux.Handle("/caldav/", caldavHandler)
	davMux.Handle("/.well-known/caldav", caldavHandler)
	davMux.Handle("/", webdavHandler)
	webdavServer := &http.Server{
		Addr:              cfg.WebDAV.Address,
		Handler:           davMux,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	server := api.NewServer()
	server.RegisterMiddlewares(
		cors.New(cors.Config{
			AllowOrigins:     cfg.Server.CORSOrigins,
			AllowMethods:     []string{fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete},
			AllowHeaders:     []string{"Content-Type", "Authorization"},
			AllowCredentials: true,
		}),
		auth.RequireSession(kratos, cacheStore),
		auth.ResolveUser(db.Users, adminService, kratosAdmin, cacheStore),
		auth.RequireMFA(),
	)
	nodesEntity := nodes.New(db.Pool, storage, taskQueue, ingestQueue, node, adminService, driveService)
	nodesEntity.SetNotifications(notificationService)
	nodesEntity.SetCache(cacheStore)
	filesEntity := files.New(db.Pool, storage, taskQueue, ingestQueue, node, adminService, driveService)
	filesEntity.SetWOPI(wopiService)
	filesEntity.SetNotifications(notificationService)
	filesEntity.SetMetadata(metadataService)
	filesEntity.SetMetadataQueue(metadataQueue)
	filesEntity.SetCache(cacheStore)
	usersEntity := users.New(db.Pool)
	usersEntity.SetCache(cacheStore)
	searchEntity := searchhandler.New(db.Pool, searchEngine, searchService)
	searchEntity.SetCache(cacheStore)
	server.RegisterHandlers(
		adminhandler.NewPublic(adminService),
		adminhandler.New(adminService, kratosAdmin),
		usersEntity,
		nodesEntity,
		nodes.NewPublicShareLinkHandler(nodesEntity),
		filesEntity,
		searchEntity,
		chathandler.New(chatService),
		notificationhandler.New(notificationService),
		webdavhandler.New(db.Pool, adminService, webdavHandler.Credentials()),
		calendarhandler.New(calendarService, adminService, notificationService),
	)
	if wopiService.Enabled() {
		server.RegisterRootHandlers(wopihandler.New(db.Pool, storage, wopiService, adminService, node, taskQueue, ingestQueue, metadataQueue))
		slog.Info("office editor enabled", slog.String("editor_url", cfg.WOPI.EditorPublicURL))
	}
	server.RegisterAuthHook(kratosCallback)

	serverErr := make(chan error, 2)
	go func() {
		err := server.Start(cfg.Server.Address)
		if err != nil {
			serverErr <- err
		}
	}()
	go func() {
		slog.Info("webdav server listening", slog.String("address", cfg.WebDAV.Address))
		if err := webdavServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		slog.Error("api server error", slog.String("error", err.Error()))
		return
	case <-ctx.Done():
		slog.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	shutdownErr := server.StopWithContext(shutdownCtx)
	if shutdownErr != nil {
		slog.Error("error during server shutdown", slog.String("error", shutdownErr.Error()))
		return
	}
	if err := webdavServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("error during webdav shutdown", slog.String("error", err.Error()))
		return
	}
	slog.Info("server stopped")
}
