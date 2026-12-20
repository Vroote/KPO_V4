package messaging

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const confirmTimeout = 3 * time.Second

// Publisher is used by a single worker, with at most one message in flight.
type Publisher struct {
	address string
	socket  net.Conn
	conn    *amqp.Connection
	channel *amqp.Channel
	returns <-chan amqp.Return
	queues  map[string]bool
}

func NewPublisher(address string) *Publisher {
	return &Publisher{address: address}
}

func (p *Publisher) Close() {
	if p.conn != nil {
		_ = p.conn.CloseDeadline(time.Now().Add(250 * time.Millisecond))
		p.conn = nil
	}
}

func (p *Publisher) Publish(ctx context.Context, queue string, id int64, payload []byte) (err error) {
	ctx, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	defer func() {
		if err != nil {
			p.Close()
		}
	}()

	if err := p.connect(ctx); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	if err := p.socket.SetDeadline(deadline); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			_ = p.socket.SetDeadline(time.Time{})
		}
	}()

	if !p.queues[queue] {
		if _, err := p.channel.QueueDeclare(queue, true, false, false, false, nil); err != nil {
			return fmt.Errorf("declare queue %s: %w", queue, err)
		}
		p.queues[queue] = true
	}

	confirmation, err := p.channel.PublishWithDeferredConfirm("", queue, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    strconv.FormatInt(id, 10),
		Body:         payload,
	})
	if err != nil {
		return fmt.Errorf("publish to %s: %w", queue, err)
	}

	select {
	case returned, ok := <-p.returns:
		if !ok {
			return errors.New("RabbitMQ channel closed before confirmation")
		}
		return returnError(returned)
	case <-confirmation.Done():
		// RabbitMQ sends basic.return before basic.ack for unroutable messages.
		// The AMQP client buffers the return before dispatching that confirmation.
		select {
		case returned, ok := <-p.returns:
			if ok {
				return returnError(returned)
			}
		default:
		}
		if !confirmation.Acked() {
			return errors.New("RabbitMQ did not acknowledge the message")
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for RabbitMQ confirmation: %w", ctx.Err())
	}
}

func (p *Publisher) connect(ctx context.Context) error {
	if p.conn != nil && !p.conn.IsClosed() && !p.channel.IsClosed() {
		return nil
	}
	p.Close()

	deadline, _ := ctx.Deadline()
	conn, socket, err := dial(ctx, p.address)
	if err != nil {
		return err
	}
	p.conn = conn
	p.socket = socket

	if err := p.socket.SetDeadline(deadline); err != nil {
		return err
	}
	channel, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel: %w", err)
	}
	if err := channel.Confirm(false); err != nil {
		return fmt.Errorf("enable RabbitMQ publisher confirms: %w", err)
	}
	p.channel = channel
	p.returns = channel.NotifyReturn(make(chan amqp.Return, 1))
	p.queues = make(map[string]bool)
	return nil
}

func returnError(returned amqp.Return) error {
	return fmt.Errorf("RabbitMQ returned message %s from %s: %d %s",
		returned.MessageId, returned.RoutingKey, returned.ReplyCode, returned.ReplyText)
}
