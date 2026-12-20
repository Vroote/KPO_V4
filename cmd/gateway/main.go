package main

import (
	"log"

	"vyshmarket/internal/api"
	"vyshmarket/internal/gateway"
)

func main() {
	handler, err := gateway.NewHandler(
		api.Env("ORDERS_URL", "http://orders:8080"),
		api.Env("PAYMENTS_URL", "http://payments:8080"),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(api.Serve("gateway", handler))
}
