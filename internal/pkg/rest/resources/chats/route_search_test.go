package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetSearch(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("filters reach the domain, results carry their chat", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Search(mock.Anything, ws, module.Actor{User: me}, mock.MatchedBy(func(p module.SearchParams) bool {
			return p.Query == "plan" && p.Chat != nil && *p.Chat == chat && p.ByRelevance && p.Author == nil
		})).Return([]module.SearchResult{{
			ID:       types.NewIDV7Random(),
			Chat:     chat,
			Kind:     repository.ChatMessageKindText,
			ChatName: "general",
			ChatKind: repository.ChatKindChannel,
		}}, true, nil).
			Once()
		resp, err := r.HandleGetSearch(t.Context(), chats.GetSearchInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Query: "plan",
			Chat: types.NewNullIDV7FromIDV7(&chat), Sort: "relevant",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.SearchOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, chat, out.List[0].Chat)
		assert.Equal(t, "general", out.List[0].ChatName)
		assert.Equal(t, "channel", out.List[0].ChatKind)
		assert.True(t, out.More)
	})

	t.Run("no word is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().
			Search(mock.Anything, ws, mock.Anything, mock.Anything).
			Return(nil, false, module.ErrInvalidQuery).
			Once()
		_, err := r.HandleGetSearch(t.Context(), chats.GetSearchInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Query: "?!",
		})
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))
	})
}
