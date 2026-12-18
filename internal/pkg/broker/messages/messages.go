// Package messages defines the message types used in the broker.
package messages

// Message is the interface that all messages must implement.
type Message interface {
	GetType() Type
}
