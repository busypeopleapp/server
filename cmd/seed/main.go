// Package main provides a CLI tool to seed the database with fake data.
//
// Usage:
//
//	go run ./cmd/seed -n 2000 -t user
//	go run ./cmd/seed -n 50 -t workspace
//	go run ./cmd/seed -n 10 -t plans
//	go run ./cmd/seed -n 200 -t projects
//	go run ./cmd/seed -n 5000 -t tasks
//	go run ./cmd/seed -n 50 -t notifications [-email someone@example.com]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
)

func main() {
	n := flag.Int("n", 100, "number of elements to seed")
	t := flag.String("t", "", "type to seed: users, workspaces, plans, projects, tasks, notifications")
	email := flag.String("email", "", "notifications only: the user to notify, across all their workspaces")
	flag.Parse()

	if *t == "" {
		fmt.Fprintln(os.Stderr, "error: -t flag is required (users, workspaces, plans, projects, tasks, notifications)")
		flag.Usage()
		os.Exit(1)
	}

	seedType := strings.ToLower(*t)
	count := *n

	app := fx.New(
		fx.NopLogger,
		db.Module,
		log.Module,
		fx.Invoke(func(lc fx.Lifecycle, dbHandler db.Handler, logger *zap.Logger, shutdown fx.Shutdowner) {
			lc.Append(fx.Hook{
				OnStart: func(ctx context.Context) error {
					defer shutdown.Shutdown() //nolint:errcheck // best effort

					s := &seeder{
						db:     dbHandler,
						logger: logger,
					}

					switch seedType {
					case "users":
						return s.seedUsers(ctx, count)
					case "workspaces":
						return s.seedWorkspaces(ctx, count)
					case "plans":
						return s.seedPlans(ctx, count)
					case "projects":
						return s.seedProjects(ctx, count)
					case "tasks":
						return s.seedTasks(ctx, count)
					case "notifications":
						return s.seedNotifications(ctx, count, *email)
					default:
						return fmt.Errorf(
							"unknown seed type: %s (expected: users, workspaces, plans, projects, tasks, notifications)",
							seedType,
						)
					}
				},
			})
		}),
	)

	if err := app.Start(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", err.Error())
		os.Exit(1)
	}
	<-app.Wait()
}
