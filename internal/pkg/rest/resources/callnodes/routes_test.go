package callnodes_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/callnodes"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func node(kind repository.CallNodeKind) *module.Node {
	return &module.Node{
		ID: types.NewIDV7Random(), Kind: kind, Name: "node", Capacity: 100,
		State: repository.CallNodeStateActive, StateChangedAt: time.Now(), Health: module.HealthRegistered,
	}
}

func Test_HandleGet(t *testing.T) {
	r, m := getInstance(t)
	n := node(repository.CallNodeKindSfu)
	m.On("List", mock.Anything, mock.MatchedBy(func(p module.ListParams) bool {
		return *p.Name == "no" && *p.Kind == repository.CallNodeKindSfu && p.OrderByName && p.Desc
	})).Return([]*module.Node{n}, int64(1), nil).Once()

	resp, err := r.HandleGet(t.Context(), callnodes.ListInput{Name: "no", Kind: "sfu", Order: "name", OrderDesc: true})
	require.NoError(t, err)
	out, ok := resp.Response.(callnodes.NodesOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, n.ID, out.List[0].ID)
}

// What does not apply, or is not known yet, is null: never 0 nor absent.
func Test_NodeOutput_nulls(t *testing.T) {
	r, m := getInstance(t)
	n := node(repository.CallNodeKindTurn)
	n.TURNURLs = []string{"turn:turn.example.test"}
	m.On("Get", mock.Anything, n.ID).Return(n, nil).Once()

	resp, err := r.HandleGetByID(t.Context(), callnodes.GetInput{ID: n.ID})
	require.NoError(t, err)
	raw, err := json.Marshal(resp.Response)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	for _, field := range []string{
		"region", "url", "accepts_calls", "calls", "devices", "relays", "load_at", "bandwidth_out", "cpu", "version",
		"last_seen_at", "down_since", "public_ips", "key_conflict_at",
	} {
		value, present := out[field]
		assert.True(t, present, field)
		assert.Nil(t, value, field)
	}
	assert.Equal(t, []any{"turn:turn.example.test"}, out["turn_urls"])
}

func Test_HandlePost(t *testing.T) {
	r, m := getInstance(t)
	in := callnodes.PostInput{
		AuthenticatedInstanceAdmin: admin(t),
		Kind:                       "sfu",
		Name:                       "calls-1",
		URL:                        "wss://sfu.example.test/",
		Capacity:                   100,
		State:                      "draining",
	}
	n := node(repository.CallNodeKindSfu)
	m.On("Create", mock.Anything, module.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100,
		State: repository.CallNodeStateDraining, Actor: new(in.User.ID()),
	}).Return(n, "bpn_key", nil).Once()

	resp, err := r.HandlePost(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
	out, ok := resp.Response.(callnodes.NodeKeyOutput)
	require.True(t, ok)
	assert.Equal(t, "bpn_key", out.Key)
	assert.Equal(t, "https://api.example.test", out.ControlURL)
	assert.Equal(t, n.ID, out.Node.ID)
}

func Test_HandlePatch(t *testing.T) {
	r, m := getInstance(t)
	in := callnodes.PatchInput{
		AuthenticatedInstanceAdmin: admin(t), ID: types.NewIDV7Random(), State: new("draining"), Region: new(""),
	}
	m.On("Update", mock.Anything, in.ID, module.UpdateParams{
		State: new(repository.CallNodeStateDraining), Region: new(""), Actor: new(in.User.ID()),
	}).Return(node(repository.CallNodeKindSfu), nil).Once()

	resp, err := r.HandlePatch(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func Test_HandlePostKey(t *testing.T) {
	r, m := getInstance(t)
	in := callnodes.PostKeyInput{AuthenticatedInstanceAdmin: admin(t), ID: types.NewIDV7Random(), DropOld: true}
	m.On("ReplaceKey", mock.Anything, in.ID, true, new(in.User.ID())).
		Return(node(repository.CallNodeKindSfu), "bpn_key", nil).Once()

	resp, err := r.HandlePostKey(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(callnodes.NodeKeyOutput)
	require.True(t, ok)
	assert.Equal(t, "bpn_key", out.Key)
}

func Test_HandleDelete(t *testing.T) {
	in := callnodes.DeleteInput{AuthenticatedInstanceAdmin: admin(t), ID: types.NewIDV7Random()}

	t.Run("in use", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Delete", mock.Anything, in.ID, false, new(in.User.ID())).
			Return(module.InUseError{Calls: new(int64(2)), Devices: new(int64(6))}).Once()

		_, err := r.HandleDelete(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.CallNodeInUse, restErr.Type)
		assert.Equal(t, http.StatusConflict, restErr.Type.GetStatus())
		assert.Equal(t, &resterrors.ErrorData{Calls: new(int64(2)), Devices: new(int64(6))}, restErr.Data)
	})

	t.Run("by force", func(t *testing.T) {
		r, m := getInstance(t)
		forced := in
		forced.Force = true
		m.On("Delete", mock.Anything, in.ID, true, new(in.User.ID())).Return(nil).Once()

		_, err := r.HandleDelete(t.Context(), forced)
		require.NoError(t, err)
	})
}

func Test_HandleGetKeys(t *testing.T) {
	r, m := getInstance(t)
	waiting := module.NodeRef{ID: types.NewIDV7Random(), Name: "calls-1"}
	m.On("KeyStates", mock.Anything).Return([]module.KeyState{
		{
			Kind: repository.CallKeyKindRoom, Rotatable: true, ID: new("r1"), Rotating: new(true),
			WaitingNodes: []module.NodeRef{waiting},
		},
		{Kind: repository.CallKeyKindTurn},
	}, nil).Once()

	resp, err := r.HandleGetKeys(t.Context(), callnodes.GetKeysInput{})
	require.NoError(t, err)
	assert.Equal(t, callnodes.KeysOutput{List: []callnodes.KeyOutput{
		{
			Kind: repository.CallKeyKindRoom, Rotatable: true, ID: new("r1"), Rotating: new(true),
			WaitingNodes: []callnodes.WaitingNodeOutput{{ID: waiting.ID, Name: "calls-1"}},
		},
		{Kind: repository.CallKeyKindTurn},
	}}, resp.Response)
}

func Test_HandlePostRotate_errors(t *testing.T) {
	for want, err := range map[resterrors.ErrorType]error{
		resterrors.CallKeyRotating:   module.ErrKeyRotating,
		resterrors.CallTurnSecretSet: module.ErrTURNSecretSet,
	} {
		t.Run(string(want), func(t *testing.T) {
			r, m := getInstance(t)
			in := callnodes.PostRotateInput{AuthenticatedInstanceAdmin: admin(t), Kind: "turn"}
			m.On("RotateKey", mock.Anything, repository.CallKeyKindTurn, false, new(in.User.ID())).
				Return(module.KeyState{}, err).Once()

			_, got := r.HandlePostRotate(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, got, &restErr)
			assert.Equal(t, want, restErr.Type)
			assert.Equal(t, http.StatusConflict, restErr.Type.GetStatus())
		})
	}
}

func Test_errors(t *testing.T) {
	for name, tt := range map[string]struct {
		err    error
		want   resterrors.ErrorType
		fields []string
	}{
		"no such node": {module.ErrNoSuchNode, resterrors.NotFound, nil},
		"used name":    {module.ErrUsedName, resterrors.CallNodeNameUsed, []string{"name"}},
		"embedded":     {module.ErrEmbedded, resterrors.CallNodeEmbedded, nil},
		"several fields": {
			errors.Join(module.ErrMissingURL, module.ErrTURNURLsNotAllowed, module.ErrInvalidCapacity),
			resterrors.InvalidRequest, []string{"url", "turn_urls", "capacity"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			in := callnodes.PatchInput{AuthenticatedInstanceAdmin: admin(t), ID: types.NewIDV7Random()}
			m.On("Update", mock.Anything, in.ID, mock.Anything).Return(nil, tt.err).Once()

			_, err := r.HandlePatch(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tt.want, restErr.Type)
			fields := make([]string, 0, len(restErr.Fields))
			for f := range restErr.Fields {
				fields = append(fields, f)
			}
			assert.ElementsMatch(t, tt.fields, fields)
		})
	}

	t.Run("a database error stays one", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Get", mock.Anything, mock.Anything).Return(nil, db.ErrDB).Once()
		_, err := r.HandleGetByID(t.Context(), callnodes.GetInput{})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
