package messages

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidEnvelope is returned when an envelope is invalid.
	ErrInvalidEnvelope = errors.New("invalid envelope")
	// ErrInvalidMessage is returned when a message in an envelop is invalid.
	ErrInvalidMessage = errors.New("invalid message")
	// ErrUnexpectedMessageType is returned when the message type is not the one
	// expected.
	ErrUnexpectedMessageType = errors.New("unexpected message type")
)

// Envelope is the structure that wraps a message with metadata.
type Envelope struct {
	Channel       string         `json:"channel"`
	CorrelationID types.NullIDV7 `json:"correlation_id,omitzero"`
	CreatedAt     time.Time      `json:"created_at"`
	Data          []byte         `json:"data"`
	ID            types.IDV7     `json:"id"`
	PublishedAt   *time.Time     `json:"published_at,omitempty"`
	RoutingKey    string         `json:"routing_key,omitempty"`
	Type          Type           `json:"type"`
}

// NewEnvelope creates a new Envelope with the given channel and data.
func NewEnvelope(channel string, msg Message, correlationID types.NullIDV7) (*Envelope, error) {
	env := &Envelope{
		Channel:       channel,
		CorrelationID: correlationID,
		CreatedAt:     time.Now(),
		ID:            types.NewIDV7Random(),
		Type:          msg.GetType(),
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	env.Data = b
	return env, nil
}

// Validate checks if the envelope is valid.
func (e *Envelope) Validate() error {
	if e.ID.Zero() {
		return fmt.Errorf("%w: empty identifier", ErrInvalidEnvelope)
	}
	if e.CreatedAt.IsZero() {
		return fmt.Errorf("%w: missing created at", ErrInvalidEnvelope)
	}
	if _, err := ParseType(string(e.Type)); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidEnvelope, err)
	}
	return nil
}

// GetInsertOutboxParams returns the parameters to add the envelope to the outbox
// repository.
func (e *Envelope) GetInsertOutboxParams(priority uint8) *repository.InsertOutboxParams {
	return &repository.InsertOutboxParams{
		Channel:       e.Channel,
		CorrelationID: e.CorrelationID,
		CreatedAt:     e.CreatedAt,
		Data:          e.Data,
		ID:            e.ID,
		Priority:      priority,
		RoutingKey:    db.NullString(e.RoutingKey),
		Type:          e.Type.String(),
	}
}

// ParseEnvelope parses the given data into an Envelope.
func ParseEnvelope(data []byte) (*Envelope, error) {
	env := &Envelope{}
	if err := json.Unmarshal(data, env); err != nil {
		return nil, fmt.Errorf("%w: failed to unmarshal json: %w", ErrInvalidEnvelope, err)
	}
	if err := env.Validate(); err != nil {
		return nil, err
	}
	return env, nil
}

// EnvelopeFromDB converts a repository.Outbox entry to an Envelope.
func EnvelopeFromDB(ent *repository.Outbox) *Envelope {
	env := &Envelope{
		Channel:       ent.Channel,
		CorrelationID: ent.CorrelationID,
		CreatedAt:     ent.CreatedAt,
		Data:          ent.Data,
		ID:            ent.ID,
		RoutingKey:    db.ToString(ent.RoutingKey),
		Type:          Type(ent.Type),
	}
	if ent.PublishedAt.Valid {
		env.PublishedAt = &ent.PublishedAt.Time
	}
	return env
}

// FromEnvelope returns the message contained in the envelope.
func FromEnvelope[T Message](env *Envelope) (T, error) {
	var msg T

	if env.Type != msg.GetType() {
		return msg, fmt.Errorf("%w: expected %s got %s", ErrUnexpectedMessageType, msg.GetType(), env.Type)
	}

	if err := json.Unmarshal(env.Data, &msg); err != nil {
		return msg, fmt.Errorf("%w: failed to unmarshal message: %w", ErrInvalidMessage, err)
	}
	return msg, nil
}
