package labels_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

type mocks struct {
	read  pgxmock.PgxConnIface
	write pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*labels.Instance, *mocks) {
	t.Helper()
	handler, read, write := testhelpers.GetTestDB(t)
	return labels.New(handler, zap.NewNop()), &mocks{read: read, write: write}
}

// categoryColumns are the columns of labels_keys.
var categoryColumns = []string{
	"id",
	"workspace",
	"project",
	"name",
	"short",
	"description",
	"color",
	"priority",
	"multiple",
	"created_at",
	"updated_at",
	"project_group",
}

// valueColumns are the columns of labels_values.
var valueColumns = []string{
	"id", "category", "value", "short", "description", "color", "position", "created_at", "updated_at",
}

// categoryRow is a labels_keys row of a scope.
func categoryRow(id types.IDV7, scope labels.Scope, name string, multiple bool) *pgxmock.Rows {
	return pgxmock.NewRows(categoryColumns).AddRow(
		id, scope.Workspace, types.NewNullIDV7FromIDV7(scope.Project), name, nil, nil, labels.DefaultColor,
		int16(labels.DefaultPriority), multiple, time.Now(), time.Now(), types.NewNullIDV7FromIDV7(scope.Group),
	)
}

// expectProjectGroup expects the lock of a project whose category names
// are checked, answering its group (nil: none).
func expectProjectGroup(m *mocks, project types.IDV7, group *types.IDV7) {
	m.write.ExpectQuery("-- name: LockLabelsProject").WithArgs(project).
		WillReturnRows(pgxmock.NewRows([]string{"project_group"}).AddRow(types.NewNullIDV7FromIDV7(group)))
}

// expectNamesUsed expects the lock of a group and the check of names
// across its scopes, answering which are used.
func expectNamesUsed(m *mocks, group types.IDV7, args []any, nameUsed, shortUsed bool) {
	m.write.ExpectQuery("-- name: LockLabelsProjectGroup").WithArgs(group).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(group))
	m.write.ExpectQuery("-- name: SelectLabelKeyNamesUsed").WithArgs(args...).
		WillReturnRows(pgxmock.NewRows([]string{"name_used", "short_used"}).AddRow(nameUsed, shortUsed))
}

// valueRows are labels_values rows.
func valueRows(values ...labels.Value) *pgxmock.Rows {
	rows := pgxmock.NewRows(valueColumns)
	for _, v := range values {
		rows.AddRow(v.ID, v.Category, v.Name, nil, nil, labels.DefaultColor, v.Position, time.Now(), time.Now())
	}
	return rows
}
