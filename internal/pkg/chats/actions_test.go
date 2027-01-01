package chats_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// hearing is a set up integration that hears of its actions.
func hearing() integrations.Integration {
	return integrations.Integration{SetUp: true, Manifest: integrations.Manifest{
		Scopes: []integrations.Scope{integrations.ScopeChatsRead, integrations.ScopeChatsWrite},
		Events: []integrations.Event{integrations.EventMessageAction},
	}}
}

// onlySending is an integration whose direct chats are read-only.
func onlySending() integrations.Integration {
	return integrations.Integration{SetUp: true, Manifest: integrations.Manifest{
		DirectChats: integrations.DirectChatsReadOnly,
	}}
}

func expectIntegrationOf(m *mocks, ws, bot types.IDV7, in integrations.Integration, err error) {
	m.callBots.EXPECT().BotIntegration(mock.Anything, ws, bot, mock.Anything).Return(in, err).Once()
}

// expectSees expects the check that a bot is in a chat.
func expectSees(m *mocks, ws, chat, bot types.IDV7, sees bool) {
	m.write.ExpectQuery("-- name: IntegrationBotSeesChat").WithArgs(bot, ws, chat).
		WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(sees))
}

// named is an action with a name in English.
func named(target chats.ActionTarget) chats.Action {
	return chats.Action{Name: integrations.LocalizedText{"en_US": "Go"}, Target: target}
}

func callback(key string) chats.Action {
	return named(chats.ActionTarget{Type: chats.ActionCallback, Key: key})
}

// payloadOf is what a message with actions stores.
func payloadOf(t *testing.T, actions ...chats.Action) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"actions": actions})
	require.NoError(t, err)
	return b
}

// jsonArg matches a JSON argument, whatever its layout.
type jsonArg string

// Match implements pgxmock.Argument.
func (a jsonArg) Match(v any) bool {
	b, ok := v.([]byte)
	return ok && string(b) == string(a)
}

func actionChannel(ws types.IDV7) testChat {
	return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}
}

func TestInstance_Send_dimmedNotAllowed(t *testing.T) {
	bot := chats.Actor{User: types.NewIDV7Random(), Bot: true}
	for name, p := range map[string]chats.SendParams{
		"a person's": {Body: "x", Actor: chats.Actor{User: types.NewIDV7Random()}},
		"a poll": {Body: "x", Actor: bot, Poll: &chats.PollParams{
			Options: []string{"a", "b"},
		}},
		"encrypted": {Ciphertext: []byte("x"), Epoch: new(int64(1)), Generation: new(int64(1)), Actor: bot},
	} {
		t.Run(name, func(t *testing.T) {
			i, _ := getInstance(t)
			p.ID, p.Dimmed = types.NewIDV7Random(), true
			_, err := i.Send(t.Context(), types.NewIDV7Random(), types.NewIDV7Random(), p)
			require.ErrorIs(t, err, chats.ErrDimmedNotAllowed)
		})
	}
}

func TestInstance_Send_invalidActions(t *testing.T) {
	ws, bot := types.NewIDV7Random(), types.NewIDV7Random()
	link := named(chats.ActionTarget{Type: chats.ActionURL, URL: "https://example.com"})
	with := func(change func(a *chats.Action)) chats.Action {
		a := link
		change(&a)
		return a
	}
	send := func(t *testing.T, p chats.SendParams) error {
		t.Helper()
		i, m := getInstance(t)
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceMessageMaxLength).
			Return(int64(4000), nil).Maybe()
		p.ID = types.NewIDV7Random()
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), p)
		return err
	}

	t.Run("a person puts none", func(t *testing.T) {
		require.ErrorIs(t, send(t, chats.SendParams{
			Body: "x", Actions: []chats.Action{link}, Actor: chats.Actor{User: bot},
		}), chats.ErrActionsNotAllowed)
	})

	t.Run("not on an encrypted message", func(t *testing.T) {
		require.ErrorIs(t, send(t, chats.SendParams{
			Ciphertext: []byte("x"), Actions: []chats.Action{link}, Actor: chats.Actor{User: bot, Bot: true},
		}), chats.ErrActionsNotAllowed)
	})

	for name, tc := range map[string]struct {
		actions []chats.Action
		problem string
	}{
		"too many": {[]chats.Action{link, link, link, link, link, link}, "actions: at most 5"},
		"no English name": {
			[]chats.Action{with(func(a *chats.Action) { a.Name = integrations.LocalizedText{"fr_FR": "Aller"} })},
			"actions[0].name",
		},
		"a name too long": {
			[]chats.Action{with(func(a *chats.Action) {
				a.Name = integrations.LocalizedText{"en_US": strings.Repeat("é", 65)}
			})},
			"actions[0].name",
		},
		"an unknown style": {
			[]chats.Action{link, with(func(a *chats.Action) { a.Style = "pink" })}, "actions[1].style",
		},
		"an icon without a name": {
			[]chats.Action{with(func(a *chats.Action) { a.Icon = &forms.Icon{Position: forms.IconRight} })},
			"actions[0].icon.name",
		},
		"an icon with an address": {
			[]chats.Action{with(func(a *chats.Action) { a.Icon = &forms.Icon{Name: "https://example.com/a.svg"} })},
			"actions[0].icon.name",
		},
		"an icon with a name too long": {
			[]chats.Action{with(func(a *chats.Action) { a.Icon = &forms.Icon{Name: strings.Repeat("a", 65)} })},
			"actions[0].icon.name",
		},
		"an icon elsewhere, on a disabled one": {
			[]chats.Action{link, {
				Name: link.Name, Disabled: true, Icon: &forms.Icon{Name: "check", Position: "top"},
			}},
			"actions[1].icon.position",
		},
		"expired already": {
			[]chats.Action{with(func(a *chats.Action) { a.ExpiresAt = new(time.Now().Add(-time.Second)) })},
			"actions[0].expires_at",
		},
		"once, but not a callback": {
			[]chats.Action{with(func(a *chats.Action) { a.Once = true })}, "actions[0].once",
		},
		"a link that is not https": {
			[]chats.Action{named(chats.ActionTarget{Type: chats.ActionURL, URL: "javascript:alert(1)"})},
			"actions[0].target: url",
		},
		"a link with credentials": {
			[]chats.Action{named(chats.ActionTarget{Type: chats.ActionURL, URL: "https://a:b@example.com"})},
			"actions[0].target: url",
		},
		"an item without its id": {
			[]chats.Action{named(chats.ActionTarget{Type: chats.ActionTask})}, "actions[0].target: id",
		},
		"a callback without its key": {[]chats.Action{callback("")}, "actions[0].target: key"},
		"a key too long":             {[]chats.Action{callback(strings.Repeat("a", 129))}, "actions[0].target: key"},
		"a key used twice": {
			[]chats.Action{callback("a"), callback("a")}, "actions[1].target: another action has this key",
		},
		"no target": {[]chats.Action{named(chats.ActionTarget{})}, "actions[0].target: is required"},
		"disabled, with a target": {
			[]chats.Action{with(func(a *chats.Action) { a.Disabled = true })}, "actions[0].disabled",
		},
		"disabled, once": {
			[]chats.Action{{Name: link.Name, Disabled: true, Once: true}}, "actions[0].disabled",
		},
		"disabled, without a name": {[]chats.Action{{Disabled: true}}, "actions[0].name"},
		"an unknown target":        {[]chats.Action{named(chats.ActionTarget{Type: "rocket"})}, "actions[0].target: unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			err := send(t, chats.SendParams{Body: "x", Actions: tc.actions, Actor: chats.Actor{User: bot, Bot: true}})
			var invalid *chats.InvalidActionsError
			require.ErrorAs(t, err, &invalid)
			require.Len(t, invalid.Problems, 1)
			assert.Contains(t, invalid.Problems[0], tc.problem)
			assert.ErrorContains(t, err, tc.problem)
		})
	}

	t.Run("not with a poll", func(t *testing.T) {
		err := send(t, chats.SendParams{
			Body: "x", Actions: []chats.Action{link}, Actor: chats.Actor{User: bot, Bot: true},
			Poll: &chats.PollParams{Options: []string{"a", "b"}},
		})
		var invalid *chats.InvalidActionsError
		require.ErrorAs(t, err, &invalid)
	})
}

func TestInstance_Send_actions(t *testing.T) {
	ws, bot := types.NewIDV7Random(), types.NewIDV7Random()
	taskColumns := []string{
		"id", "project", "number", "parent_task", "name", "assignee", "status", "milestone", "sprint", "due_date",
		"completed_at", "closed", "archived_at", "created_by", "created_at", "updated_at",
	}
	expectTask := func(m *mocks, task, project types.IDV7) {
		m.write.ExpectQuery("-- name: SelectIntegrationTask").WithArgs(task).
			WillReturnRows(m.write.NewRows(taskColumns).AddRow(
				task, project, int64(42), types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{},
				pgtype.Int4{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false, pgtype.Timestamptz{},
				types.NullIDV7{}, time.Now(), time.Now(),
			))
	}
	expectSees := func(m *mocks, project types.IDV7, sees bool) {
		m.write.ExpectQuery("-- name: IntegrationBotSeesProject").WithArgs(project, ws, bot).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(sees))
	}
	// begin expects a bot's message up to the check of its actions.
	begin := func(t *testing.T, m *mocks, c testChat, id types.IDV7) {
		t.Helper()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, bot, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
	}

	t.Run("stored with what links need", func(t *testing.T) {
		i, m := getInstance(t)
		c, id := actionChannel(ws), types.NewIDV7Random()
		task, project, page, event, calendar := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random(), types.NewIDV7Random()
		i.SetEventLocator(func(_ context.Context, _ pgx.Tx, w, b, e types.IDV7) (types.IDV7, bool, error) {
			return calendar, w == ws && b == bot && e == event, nil
		})
		done := callback("done")
		done.Style, done.Once = chats.ActionStyleInfo, true
		done.Icon = &forms.Icon{Name: "bot", Position: forms.IconRight}
		sent := []chats.Action{
			named(chats.ActionTarget{Type: chats.ActionTask, ID: &task, URL: "https://ignored.example.com"}),
			named(chats.ActionTarget{Type: chats.ActionPage, ID: &page}),
			named(chats.ActionTarget{Type: chats.ActionEvent, ID: &event}),
			named(chats.ActionTarget{Type: chats.ActionProject, ID: &project}),
			done,
		}
		stored := []chats.Action{
			named(chats.ActionTarget{Type: chats.ActionTask, ID: &task, Number: 42}),
			sent[1],
			named(chats.ActionTarget{Type: chats.ActionEvent, ID: &event, Calendar: &calendar}),
			sent[3],
			done,
		}
		want := payloadOf(t, stored...)

		begin(t, m, c, id)
		expectIntegrationOf(m, ws, bot, hearing(), nil)
		expectTask(m, task, project)
		expectSees(m, project, true)
		m.documents.EXPECT().AccessDocumentInTx(
			mock.Anything, mock.Anything, ws, documents.Viewer{User: bot}, page, documents.LevelView,
		).Return(documents.Document{}, documents.LevelView, nil).Once()
		expectSees(m, project, true)
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(9)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(9), types.NewNullIDV7FromIDV7(&bot), repository.ChatMessageKindText,
				pgxmock.AnyArg(), []types.IDV7{}, false, false, jsonArg(want), types.NullIDV7{}, types.NullIDV7{},
				types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 9, author: &bot, body: "hi", payload: want,
			}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(9), ws, c.id, bot).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(9)))
		expectMessageEvent(m, c, 9, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		msg, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Body: "hi", Actions: sent, Actor: chats.Actor{User: bot, Bot: true},
		})
		require.NoError(t, err)
		assert.JSONEq(t, string(want), string(msg.Payload))
	})

	t.Run("what the bot does not see or have is refused, all told at once", func(t *testing.T) {
		i, m := getInstance(t)
		c, id := actionChannel(ws), types.NewIDV7Random()
		task, project, page, event := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		begin(t, m, c, id)
		expectIntegrationOf(m, ws, bot, integrations.Integration{SetUp: true}, nil)
		expectTask(m, task, project)
		expectSees(m, project, false)
		m.documents.EXPECT().AccessDocumentInTx(
			mock.Anything, mock.Anything, ws, documents.Viewer{User: bot}, page, documents.LevelView,
		).Return(documents.Document{}, documents.Level(0), documents.ErrNoSuchDocument).Once()
		m.write.ExpectRollback()

		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Body: "hi", Actor: chats.Actor{User: bot, Bot: true},
			Actions: []chats.Action{
				named(chats.ActionTarget{Type: chats.ActionTask, ID: &task}),
				named(chats.ActionTarget{Type: chats.ActionPage, ID: &page}),
				named(chats.ActionTarget{Type: chats.ActionEvent, ID: &event}),
				named(chats.ActionTarget{Type: chats.ActionSettings}),
				callback("done"),
			},
		})
		var invalid *chats.InvalidActionsError
		require.ErrorAs(t, err, &invalid)
		assert.Equal(t, []string{
			"actions[0].target: the bot sees no such task",
			"actions[1].target: the bot sees no such page",
			"actions[2].target: the bot sees no such event",
			"actions[3].target: the manifest has no settings_url",
			"actions[4].target: the manifest must ask for the event message.action",
		}, invalid.Problems)
	})
}

func TestInstance_EditMessage_actions(t *testing.T) {
	ws, bot := types.NewIDV7Random(), types.NewIDV7Random()
	author := chats.Actor{User: bot, Bot: true}
	c := actionChannel(ws)
	old := callback("old")

	// begin expects the edit of a message with the action old.
	begin := func(t *testing.T, m *mocks, id types.IDV7, payload []byte) {
		t.Helper()
		m.write.ExpectBegin()
		expectLock(m, c, bot, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 3, author: &bot, body: "x", payload: payload,
			}.rows(m.write))
		expectAttachments(m.write, ws)
	}
	// saved expects the new version stored, the old one kept.
	saved := func(m *mocks, id types.IDV7, body string, before, after []byte) {
		m.write.ExpectExec("-- name: InsertChatMessageEdit").
			WithArgs(ws, id, pgxmock.AnyArg(), []types.IDV7{}, before, []byte("[]"), types.NewNullIDV7FromIDV7(&bot)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: UpdateChatMessageBody").
			WithArgs(body, []types.IDV7{}, false, false, after, ws, id).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 3, author: &bot, body: body, payload: after,
			}.rows(m.write))
		expectAttachments(m.write, ws)
		expectMessageEvent(m, c, 11, chats.EventMessageUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
	}

	t.Run("a new text keeps them", func(t *testing.T) {
		i, m := getInstance(t)
		id, payload := types.NewIDV7Random(), payloadOf(t, old)
		expectMaxLength(m, ws, 4000)
		begin(t, m, id, payload)
		saved(m, id, "y", payload, payload)
		_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Body: new("y")}, author)
		require.NoError(t, err)
	})

	t.Run("replaced without the text", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		begin(t, m, id, payloadOf(t, old))
		expectIntegrationOf(m, ws, bot, hearing(), nil)
		saved(m, id, "x", payloadOf(t, old), payloadOf(t, callback("new")))
		_, err := i.EditMessage(t.Context(), ws, c.id, id,
			chats.EditParams{Actions: []chats.Action{callback("new")}}, author)
		require.NoError(t, err)
	})

	t.Run("removed, the voice kept", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		voice := `{"voice":{"duration_ms":10,"waveform":[1]}`
		before := []byte(voice + `,"actions":[{"name":{"en_US":"Go"},"target":{"type":"reminders"}}]}`)
		begin(t, m, id, before)
		saved(m, id, "x", before, []byte(voice+"}"))
		_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Actions: []chats.Action{}}, author)
		require.NoError(t, err)
	})

	t.Run("replaced by a disabled one", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		after := []byte(`{"actions":[{"name":{"en_US":"Thanks"},"style":"info","disabled":true}]}`)
		begin(t, m, id, payloadOf(t, old))
		expectIntegrationOf(m, ws, bot, hearing(), nil)
		saved(m, id, "x", payloadOf(t, old), after)
		_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Actions: []chats.Action{{
			Name: integrations.LocalizedText{"en_US": "Thanks"}, Style: chats.ActionStyleInfo, Disabled: true,
		}}}, author)
		require.NoError(t, err)
	})

	t.Run("dimmed", func(t *testing.T) {
		actions := payloadOf(t, old)
		dimmed := []byte(strings.TrimSuffix(string(actions), "}") + `,"dimmed":true}`)
		alone := []byte(`{"dimmed":true}`)
		for name, tc := range map[string]struct {
			before, after []byte
			edit          chats.EditParams
		}{
			"alone":                     {nil, alone, chats.EditParams{Dimmed: new(true)}},
			"its buttons stay":          {actions, dimmed, chats.EditParams{Dimmed: new(true)}},
			"with its buttons removed":  {actions, alone, chats.EditParams{Actions: []chats.Action{}, Dimmed: new(true)}},
			"its buttons removed later": {dimmed, alone, chats.EditParams{Actions: []chats.Action{}}},
			"as usual again":            {dimmed, actions, chats.EditParams{Dimmed: new(false)}},
			"nothing left":              {alone, nil, chats.EditParams{Dimmed: new(false)}},
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				id := types.NewIDV7Random()
				begin(t, m, id, tc.before)
				saved(m, id, "x", tc.before, tc.after)
				msg, err := i.EditMessage(t.Context(), ws, c.id, id, tc.edit, author)
				require.NoError(t, err)
				assert.Equal(t, string(tc.after), string(msg.Payload))
			})
		}
		for name, before := range map[string][]byte{"already": alone, "already, with buttons": dimmed} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				id := types.NewIDV7Random()
				begin(t, m, id, before)
				m.write.ExpectRollback()
				_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Dimmed: new(true)}, author)
				require.NoError(t, err)
			})
		}
		t.Run("not by a person", func(t *testing.T) {
			i, _ := getInstance(t)
			_, err := i.EditMessage(t.Context(), ws, c.id, types.NewIDV7Random(),
				chats.EditParams{Dimmed: new(true)}, chats.Actor{User: bot})
			require.ErrorIs(t, err, chats.ErrDimmedNotAllowed)
		})
	})

	t.Run("the icon", func(t *testing.T) {
		with := func(a chats.Action, name string, position forms.IconPosition) chats.Action {
			a.Icon = &forms.Icon{Name: name, Position: position}
			return a
		}
		disabled := chats.Action{Name: integrations.LocalizedText{"en_US": "Thanks"}, Disabled: true}
		once := callback("once")
		once.Once = true
		used := with(once, "check", "")
		used.Used = &chats.ActionUse{By: types.NewIDV7Random(), At: time.Now().UTC()}
		moved := with(used, "check", forms.IconRight)
		asks := formButton("ask", formWith(t))
		for name, tc := range map[string]struct{ before, given, stored chats.Action }{
			"added":                    {old, with(old, "bot", forms.IconRight), with(old, "bot", forms.IconRight)},
			"another":                  {with(old, "bot", ""), with(old, "x", ""), with(old, "x", "")},
			"another side":             {with(old, "bot", ""), with(old, "bot", "right"), with(old, "bot", "right")},
			"removed":                  {with(old, "bot", ""), old, old},
			"on the left, not said":    {old, with(old, "bot", forms.IconLeft), with(old, "bot", "")},
			"on a disabled one":        {old, with(disabled, "check", ""), with(disabled, "check", "")},
			"on one that stays used":   {used, with(once, "check", forms.IconRight), moved},
			"on one that opens a form": {old, with(asks, "pencil", ""), with(asks, "pencil", "")},
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				id := types.NewIDV7Random()
				given := tc.given
				if f := given.Target.Form; f != nil {
					raw, err := json.Marshal(f)
					require.NoError(t, err)
					given.Target.Form, given.Target.RawForm = nil, raw
				}
				in := hearingForms()
				in.Manifest.Events = append(in.Manifest.Events, integrations.EventMessageAction)
				begin(t, m, id, payloadOf(t, tc.before))
				expectIntegrationOf(m, ws, bot, in, nil)
				saved(m, id, "x", payloadOf(t, tc.before), payloadOf(t, tc.stored))
				_, err := i.EditMessage(t.Context(), ws, c.id, id,
					chats.EditParams{Actions: []chats.Action{given}}, author)
				require.NoError(t, err)
			})
		}

		t.Run("the same one, its side said or not", func(t *testing.T) {
			i, m := getInstance(t)
			id := types.NewIDV7Random()
			begin(t, m, id, payloadOf(t, with(old, "bot", "")))
			expectIntegrationOf(m, ws, bot, hearing(), nil)
			m.write.ExpectRollback()
			_, err := i.EditMessage(t.Context(), ws, c.id, id,
				chats.EditParams{Actions: []chats.Action{with(old, "bot", forms.IconLeft)}}, author)
			require.NoError(t, err)
		})
	})

	t.Run("one used stays used, unless its key changes", func(t *testing.T) {
		once := callback("once")
		once.Once = true
		used := once
		used.Used = &chats.ActionUse{By: types.NewIDV7Random(), At: time.Now().UTC()}
		renamed := once
		renamed.Name = integrations.LocalizedText{"en_US": "Again"}
		kept := renamed
		kept.Used = used.Used
		other := once
		other.Target.Key = "other"
		always := callback("once")
		for name, tc := range map[string]struct{ given, stored chats.Action }{
			"the same key":       {renamed, kept},
			"another key":        {other, other},
			"no longer once":     {always, always},
			"used is not theirs": {func() chats.Action { a := other; a.Used = used.Used; return a }(), other},
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				id := types.NewIDV7Random()
				begin(t, m, id, payloadOf(t, used))
				expectIntegrationOf(m, ws, bot, hearing(), nil)
				saved(m, id, "x", payloadOf(t, used), payloadOf(t, tc.stored))
				_, err := i.EditMessage(t.Context(), ws, c.id, id,
					chats.EditParams{Actions: []chats.Action{tc.given}}, author)
				require.NoError(t, err)
			})
		}
	})

	t.Run("the same ones change nothing", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		begin(t, m, id, payloadOf(t, old))
		expectIntegrationOf(m, ws, bot, hearing(), nil)
		m.write.ExpectRollback()
		_, err := i.EditMessage(t.Context(), ws, c.id, id,
			chats.EditParams{Body: nil, Actions: []chats.Action{old}}, author)
		require.NoError(t, err)
	})
}

func TestInstance_UseAction(t *testing.T) {
	ws, me, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := actionChannel(ws)
	once := callback("once")
	once.Once, once.Icon = true, &forms.Icon{Name: "check", Position: forms.IconRight}

	// begin expects the message read, for a member of its chat.
	begin := func(m *mocks, id types.IDV7, payload []byte) {
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 3, author: &bot, body: "x", payload: payload,
			}.rows(m.write))
	}
	// told gives the changes told to the bots.
	told := func(m *mocks) []integrationevents.Change {
		var out []integrationevents.Change
		for _, call := range m.integrations.Calls {
			if change, ok := call.Arguments.Get(2).(integrationevents.Change); ok &&
				change.Type == integrationevents.MessageAction {
				out = append(out, change)
			}
		}
		return out
	}

	t.Run("the bot is told who used it", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		begin(m, id, payloadOf(t, callback("done"), once))
		expectIntegrationOf(m, ws, bot, hearing(), nil)
		expectSees(m, ws, c.id, bot, true)
		m.callBots.EXPECT().Availability(mock.Anything, ws).Return(nil).Once()
		expectAttachments(m.write, ws)
		m.write.ExpectCommit()
		used := testhelpers.WatchMetric(t, "bp_chats_messages_actions_total")
		require.NoError(t, i.UseAction(t.Context(), ws, c.id, id, "done", chats.Actor{User: me}))
		used(1)

		changes := told(m)
		require.Len(t, changes, 1)
		assert.Equal(t, &me, changes[0].Actor)
		assert.Equal(t, &c.id, changes[0].Scope)
		assert.Equal(t, []types.IDV7{bot}, changes[0].Users)
		object, ok := changes[0].Data.(integrations.MessageActionObject)
		require.True(t, ok)
		assert.Equal(t, "done", object.Key)
		assert.Equal(t, c.id, object.Chat)
	})

	t.Run("one that works once is marked as used, for everyone", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		begin(m, id, payloadOf(t, once))
		expectIntegrationOf(m, ws, bot, hearing(), nil)
		expectSees(m, ws, c.id, bot, true)
		m.callBots.EXPECT().Availability(mock.Anything, ws).Return(nil).Once()
		marked := once
		marked.Used = &chats.ActionUse{By: me, At: time.Now()}
		m.write.ExpectQuery("-- name: UpdateChatMessagePayload").WithArgs(usedBy(me), ws, id).
			WillReturnRows(testMessage{
				ws: ws, id: id, chat: c.id, seq: 3, author: &bot, body: "x", payload: payloadOf(t, marked),
			}.rows(m.write))
		expectAttachments(m.write, ws)
		expectMessageEvent(m, c, 11, chats.EventMessageUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.UseAction(t.Context(), ws, c.id, id, "once", chats.Actor{User: me}))
		assert.Len(t, told(m), 1)
	})

	expired, used := callback("expired"), once
	expired.ExpiresAt = new(time.Now().Add(-time.Minute))
	used.Used = &chats.ActionUse{By: bot, At: time.Now()}
	payload := payloadOf(t, expired, used, named(chats.ActionTarget{Type: chats.ActionReminders}))
	for name, tc := range map[string]struct {
		key  string
		want error
	}{
		"expired":     {"expired", chats.ErrActionOver},
		"used before": {"once", chats.ErrActionOver},
		"unknown":     {"nope", chats.ErrNoSuchAction},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			id := types.NewIDV7Random()
			begin(m, id, payload)
			m.write.ExpectRollback()
			require.ErrorIs(t, i.UseAction(t.Context(), ws, c.id, id, tc.key, chats.Actor{User: me}), tc.want)
			assert.Empty(t, told(m))
		})
	}

	t.Run("a bot that hears nothing", func(t *testing.T) {
		for name, expect := range map[string]func(m *mocks){
			"removed": func(m *mocks) {
				expectIntegrationOf(m, ws, bot, integrations.Integration{}, integrations.ErrNoSuchIntegration)
			},
			"no longer asked": func(m *mocks) { expectIntegrationOf(m, ws, bot, integrations.Integration{SetUp: true}, nil) },
			"switched off": func(m *mocks) {
				expectIntegrationOf(m, ws, bot, hearing(), nil)
				expectSees(m, ws, c.id, bot, true)
				m.callBots.EXPECT().Availability(mock.Anything, ws).Return(integrations.ErrUnavailable).Once()
			},
			"no longer in the chat": func(m *mocks) {
				expectIntegrationOf(m, ws, bot, hearing(), nil)
				expectSees(m, ws, c.id, bot, false)
			},
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				id := types.NewIDV7Random()
				// Not marked as used: nothing is saved.
				begin(m, id, payloadOf(t, once))
				expect(m)
				m.write.ExpectRollback()
				require.ErrorIs(t, i.UseAction(t.Context(), ws, c.id, id, "once", chats.Actor{User: me}),
					chats.ErrActionUnheard)
				assert.Empty(t, told(m))
			})
		}
	})

	t.Run("bots use none", func(t *testing.T) {
		i, _ := getInstance(t)
		require.ErrorIs(t, i.UseAction(t.Context(), ws, c.id, types.NewIDV7Random(), "done",
			chats.Actor{User: bot, Bot: true}), chats.ErrForbidden)
	})

	t.Run("members only", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectLock(m, c, me, "")
		m.write.ExpectRollback()
		require.ErrorIs(t, i.UseAction(t.Context(), ws, c.id, types.NewIDV7Random(), "done", chats.Actor{User: me}),
			chats.ErrNotMember)
	})
}

func TestInstance_BotThatOnlySends(t *testing.T) {
	ws, me, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	direct := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
		visibility: repository.ChatVisibilityClosed, directKey: directKeyOf(me, bot)}
	person := chats.Actor{User: me}
	refused := func(t *testing.T, m *mocks) {
		t.Helper()
		m.write.ExpectBegin()
		expectLock(m, direct, me, repository.ChatMemberRoleMember)
		expectIntegrationOf(m, ws, bot, onlySending(), nil)
		m.write.ExpectRollback()
	}

	t.Run("no message", func(t *testing.T) {
		i, m := getInstance(t)
		expectMaxLength(m, ws, 4000)
		refused(t, m)
		_, err := i.Send(t.Context(), ws, direct.id,
			chats.SendParams{ID: types.NewIDV7Random(), Body: "hi", Actor: person})
		require.ErrorIs(t, err, chats.ErrBotOnlySends)
		require.ErrorIs(t, err, chats.ErrReadOnly)
	})

	t.Run("no edit", func(t *testing.T) {
		i, m := getInstance(t)
		expectMaxLength(m, ws, 4000)
		refused(t, m)
		_, err := i.EditMessage(t.Context(), ws, direct.id, types.NewIDV7Random(),
			chats.EditParams{Body: new("hi")}, person)
		require.ErrorIs(t, err, chats.ErrBotOnlySends)
	})

	t.Run("no call", func(t *testing.T) {
		i, m := getInstance(t)
		expectNoQuota(t, m, ws)
		refused(t, m)
		_, err := i.StartCall(t.Context(), ws, direct.id, repository.ChatCallKindAudio, "web", person)
		require.ErrorIs(t, err, chats.ErrBotOnlySends)
	})

	t.Run("no file", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, direct, me, repository.ChatMemberRoleMember, 2)
		expectDirectMembers(m.read, direct, me, bot)
		m.callBots.EXPECT().BotIntegration(mock.Anything, ws, bot).Return(onlySending(), nil).Once()
		require.ErrorIs(t, i.CheckUpload(t.Context(), ws, direct.id, "image/png", person), chats.ErrBotOnlySends)
	})

	t.Run("the bot itself is not refused", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, direct, bot, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: direct.id, seq: 3, author: &bot, body: "same"}.rows(m.write))
		expectAttachments(m.write, ws)
		m.write.ExpectRollback()
		_, err := i.EditMessage(t.Context(), ws, direct.id, id, chats.EditParams{Body: new("same")},
			chats.Actor{User: bot, Bot: true})
		require.NoError(t, err)
	})
}

// usedBy matches a payload whose only action was used by someone, its icon kept.
type usedBy types.IDV7

// Match implements pgxmock.Argument.
func (a usedBy) Match(v any) bool {
	b, ok := v.([]byte)
	var p struct {
		Actions []chats.Action `json:"actions"`
	}
	return ok && json.Unmarshal(b, &p) == nil && len(p.Actions) == 1 && p.Actions[0].Used != nil &&
		p.Actions[0].Icon != nil && p.Actions[0].Used.By == types.IDV7(a) && !p.Actions[0].Used.At.IsZero()
}
