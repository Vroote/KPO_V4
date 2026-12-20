package messaging

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

var ErrInvalidEvent = errors.New("invalid event")

func Consume(ctx context.Context, address, queue string, handle func(context.Context, []byte) error) {
	for ctx.Err() == nil {
		err := consumeSession(ctx, address, queue, handle)
		if ctx.Err() != nil {
			return
		}
		log.Printf("consume %s: %v", queue, err)

		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func consumeSession(ctx context.Context, address, queue string, handle func(context.Context, []byte) error) error {
	setup, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, socket, err := dial(setup, address)
	if err != nil {
		return err
	}
	defer func() { _ = conn.CloseDeadline(time.Now().Add(250 * time.Millisecond)) }()

	deadline, _ := setup.Deadline()
	if err := socket.SetDeadline(deadline); err != nil {
		return err
	}
	channel, err := conn.Channel()
	if err != nil {
		return err
	}
	if _, err := channel.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := channel.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := channel.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	if err := socket.SetDeadline(time.Time{}); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case message, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ closed the delivery channel")
			}
			process, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := handle(process, message.Body)
			cancel()

			if deadlineErr := socket.SetWriteDeadline(time.Now().Add(3 * time.Second)); deadlineErr != nil {
				return deadlineErr
			}
			switch {
			case err == nil:
				if err := message.Ack(false); err != nil {
					return fmt.Errorf("acknowledge event: %w", err)
				}
			case errors.Is(err, ErrInvalidEvent):
				log.Printf("discard invalid event from %s", queue)
				if err := message.Reject(false); err != nil {
					return fmt.Errorf("reject invalid event: %w", err)
				}
			default:
				// Closing the connection returns the unacknowledged message to the queue.
				return fmt.Errorf("process event: %w", err)
			}
			if err := socket.SetWriteDeadline(time.Time{}); err != nil {
				return err
			}
		}
	}
}
