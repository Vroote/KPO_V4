package main

import (
	"context"
	"log"
	"sync"

	"vyshmarket/internal/api"
	"vyshmarket/internal/database"
	"vyshmarket/internal/messaging"
	"vyshmarket/internal/outbox"
	"vyshmarket/internal/payments"
)

func main() {
	db, err := database.Open(payments.Schema)
	if err != nil {
		log.Fatal(err)
	}
	address := api.Env("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/")
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		messaging.Consume(ctx, address, messaging.PaymentRequests, func(ctx context.Context, body []byte) error {
			return payments.ProcessPayment(ctx, db, body)
		})
	}()

	go func() {
		defer workers.Done()
		publisher := messaging.NewPublisher(address)
		defer publisher.Close()
		outbox.Run(ctx, db, publisher)
	}()

	err = api.Serve("payments", payments.NewHandler(db))
	cancel()
	workers.Wait()
	db.Close()
	log.Fatal(err)
}
