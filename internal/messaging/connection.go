package messaging

import (
	"context"
	"fmt"
	"net"

	amqp "github.com/rabbitmq/amqp091-go"
)

func dial(ctx context.Context, address string) (*amqp.Connection, net.Conn, error) {
	deadline, _ := ctx.Deadline()
	var socket net.Conn
	conn, err := amqp.DialConfig(address, amqp.Config{
		Dial: func(network, addr string) (net.Conn, error) {
			var dialer net.Dialer
			connection, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if err := connection.SetDeadline(deadline); err != nil {
				connection.Close()
				return nil, err
			}
			socket = connection
			return connection, nil
		},
	})
	if err != nil {
		if socket != nil {
			socket.Close()
		}
		return nil, nil, fmt.Errorf("connect to RabbitMQ: %w", err)
	}
	return conn, socket, nil
}
