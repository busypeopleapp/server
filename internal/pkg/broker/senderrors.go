package broker

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Azure/go-amqp"
)

// errUnavailable is what the drivers' senders return when the broker is
// unavailable.
var errUnavailable = fmt.Errorf("%w: %w", ErrPublish, ErrUnavailable)

// isMessageRefusal tells whether a broker's AMQP error is about the message
// itself, even when the broker closed the link or the connection with it:
// without counting the attempt, that message would hold back the next ones
// for ever.
func isMessageRefusal(err error) bool {
	return hasCondition(err,
		amqp.ErrCondDecodeError,
		amqp.ErrCondInvalidField,
		amqp.ErrCondMessageSizeExceeded,
		amqp.ErrCondNotAllowed,
		amqp.ErrCondNotImplemented,
		amqp.ErrCondPreconditionFailed,
	)
}

// hasCondition tells whether an error holds an AMQP error of one of the
// conditions.
func hasCondition(err error, conditions ...amqp.ErrCond) bool {
	var amqpErr *amqp.Error
	return errors.As(err, &amqpErr) && slices.Contains(conditions, amqpErr.Condition)
}
