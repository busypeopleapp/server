package broker_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/broker"
)

func TestChannel_GetPriority(t *testing.T) {
	t.Run("known channels", func(t *testing.T) {
		assert.Equal(t, uint8(10), broker.ChannelNormal.GetPriority())
		assert.Equal(t, uint8(0), broker.ChannelHigh.GetPriority())
		assert.Equal(t, uint8(20), broker.ChannelChat.GetPriority())
		assert.Equal(t, uint8(5), broker.ChannelSettings.GetPriority())
		assert.Equal(t, uint8(15), broker.ChannelProjects.GetPriority())
	})

	t.Run("unknown channel returns 255", func(t *testing.T) {
		assert.Equal(t, uint8(255), broker.Channel("unknown").GetPriority())
	})
}

func TestChannel_GetType(t *testing.T) {
	t.Run("known channels", func(t *testing.T) {
		assert.Equal(t, broker.ChannelTypeTopic, broker.ChannelNormal.GetType())
		assert.Equal(t, broker.ChannelTypeTopic, broker.ChannelHigh.GetType())
		assert.Equal(t, broker.ChannelTypeRouted, broker.ChannelChat.GetType())
		assert.Equal(t, broker.ChannelTypeRouted, broker.ChannelProjects.GetType())
		assert.Equal(t, broker.ChannelTypeFanout, broker.ChannelSettings.GetType())
	})

	t.Run("unknown channel returns Topic", func(t *testing.T) {
		assert.Equal(t, broker.ChannelTypeTopic, broker.Channel("unknown").GetType())
	})
}
