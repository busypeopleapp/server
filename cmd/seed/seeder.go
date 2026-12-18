package main

import (
	"go.uber.org/zap"

	dbPkg "busypeople.tech/server/internal/pkg/db"
)

type seeder struct {
	db     dbPkg.Handler
	logger *zap.Logger
}
