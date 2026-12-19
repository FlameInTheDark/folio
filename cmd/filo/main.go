package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"

	"github.com/FlameInTheDark/filo/cmd/filo/config"
	"github.com/FlameInTheDark/filo/internal/api"
	"github.com/FlameInTheDark/filo/internal/api/auth"
	"github.com/FlameInTheDark/filo/internal/api/handlers/files"
	"github.com/FlameInTheDark/filo/internal/api/handlers/nodes"
	"github.com/FlameInTheDark/filo/internal/api/handlers/users"
	"github.com/FlameInTheDark/filo/internal/database"
	"github.com/FlameInTheDark/filo/internal/storage/s3"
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

	kratos := auth.NewKratosClient(cfg.Auth.KratosPublicURI)
	kratosCallback := auth.NewKratosHook(db.Pool, node, cfg.Auth.KratosWebhookSecret)

	server := api.NewServer()
	server.RegisterMiddlewares(
		cors.New(cors.Config{
			AllowOrigins:     cfg.Server.CORSOrigins,
			AllowMethods:     []string{fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete},
			AllowHeaders:     []string{"Content-Type", "Authorization"},
			AllowCredentials: true,
		}),
		auth.RequireSession(kratos),
		auth.ResolveUser(db.Users),
	)
	server.RegisterHandlers(
		users.New(db.Pool),
		nodes.New(db.Pool, storage, node),
		files.New(db.Pool, storage, node),
	)
	server.RegisterAuthHook(kratosCallback)

	serverErr := make(chan error, 1)
	go func() {
		err := server.Start(cfg.Server.Address)
		if err != nil {
			serverErr <- err
		}
	}()

	// Shutdown process
	select {
	case err := <-serverErr:
		slog.Error("api server error", slog.String("error", err.Error()))
		return
	case <-ctx.Done():
		slog.Info("shutting down")
	}

	shutdwonCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	shutdownErr := server.StopWithContext(shutdwonCtx)
	if shutdownErr != nil {
		slog.Error("error during server shutdown", slog.String("error", shutdownErr.Error()))
		return
	}
	slog.Info("server stopped")
}
