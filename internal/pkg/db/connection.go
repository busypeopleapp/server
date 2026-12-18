package db

import (
	"context"
	"fmt"
	"time"

	"github.com/IBM/pgxpoolprometheus"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
)

func buildConnectionConfig(cfg ConnConfig) (*pgxpool.Config, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("invalid DSN: %w", err)
	}
	if cfg.MaxConnections < 1 {
		return nil, fmt.Errorf("invalid max connections number: %d", cfg.MaxConnections)
	}
	poolConfig.MaxConns = cfg.MaxConnections
	poolConfig.MaxConnLifetime = time.Duration(cfg.MaxConnectionLifetime) * time.Millisecond
	return poolConfig, nil
}

func buildConnection(ctx context.Context, cfg ConnConfig, isWrite bool, logger *zap.Logger) (*pgxpool.Pool, error) {
	if isWrite {
		logger = logger.With(zap.String("connection", "write"))
	} else {
		logger = logger.With(zap.String("connection", "read"))
	}

	logger.Info("connecting to database")

	poolcfg, err := buildConnectionConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("invalid configuration for database: %w", err)
	}

	conn, err := pgxpool.NewWithConfig(ctx, poolcfg)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	labels := map[string]string{
		"database": "read",
	}
	if isWrite {
		labels["database"] = "write"
	}

	if err = prometheus.Register(pgxpoolprometheus.NewCollector(conn, labels)); err != nil {
		return nil, fmt.Errorf("failed to register database metrics collector: %w", err)
	}

	if err = conn.Ping(ctx); err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	logger.Info("connected to database")
	return conn, nil
}
