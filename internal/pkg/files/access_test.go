package files_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

func Test_RequireInWorkspace(t *testing.T) {
	ws := types.NewIDV7Random()
	f := files.FromDB(&repository.File{ID: types.NewIDV7Random(), Workspace: ws})

	require.NoError(t, files.RequireInWorkspace(f, ws))
	require.ErrorIs(t, files.RequireInWorkspace(f, types.NewIDV7Random()), files.ErrNoSuchFile)
}

func Test_RequireWriter(t *testing.T) {
	me := types.NewIDV7Random()
	other := types.NewIDV7Random()
	chat := types.NewIDV7Random()
	message := types.NewIDV7Random()

	for _, c := range []struct {
		name string
		file repository.File
		want error
	}{
		{name: "a plain file has no rule of its own", file: repository.File{Uploader: types.NewNullIDV7FromIDV7(&other)}},
		{
			name: "my chat file, not sent",
			file: repository.File{Chat: types.NewNullIDV7FromIDV7(&chat), Uploader: types.NewNullIDV7FromIDV7(&me)},
		},
		{
			name: "my chat file, sent",
			file: repository.File{
				Chat: types.NewNullIDV7FromIDV7(&chat), ChatMessage: types.NewNullIDV7FromIDV7(&message),
				Uploader: types.NewNullIDV7FromIDV7(&me),
			},
			want: files.ErrAttached,
		},
		{
			name: "my chat file, taken out of its message",
			file: repository.File{
				Chat: types.NewNullIDV7FromIDV7(&chat), ChatMessage: types.NewNullIDV7FromIDV7(&message),
				Uploader: types.NewNullIDV7FromIDV7(&me), RemovedAt: db.FromTime(time.Now()),
			},
		},
		{
			name: "someone else's chat file is missing, sent or not",
			file: repository.File{
				Chat: types.NewNullIDV7FromIDV7(&chat), ChatMessage: types.NewNullIDV7FromIDV7(&message),
				Uploader: types.NewNullIDV7FromIDV7(&other),
			},
			want: files.ErrNoSuchFile,
		},
		{name: "my background", file: repository.File{Background: true, Uploader: types.NewNullIDV7FromIDV7(&me)}},
		{
			name: "someone else's background is missing",
			file: repository.File{Background: true, Uploader: types.NewNullIDV7FromIDV7(&other)},
			want: files.ErrNoSuchFile,
		},
		{name: "a background without uploader is missing", file: repository.File{Background: true}, want: files.ErrNoSuchFile},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := files.RequireWriter(files.FromDB(&c.file), me)
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}
}
