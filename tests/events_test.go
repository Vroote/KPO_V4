package tests

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"vyshmarket/internal/messaging"
	"vyshmarket/internal/orders"
	"vyshmarket/internal/payments"
)

func TestHandlersRejectInvalidPaymentEvents(t *testing.T) {
	tests := []struct {
		name    string
		process func(context.Context, *sql.DB, []byte) error
		payload string
	}{
		{"malformed request", payments.ProcessPayment, `{"order_id":`},
		{"missing request order ID", payments.ProcessPayment, `{"user_id":"alice","amount":300}`},
		{"negative amount", payments.ProcessPayment, `{"order_id":1,"user_id":"alice","amount":-300}`},
		{"blank user", payments.ProcessPayment, `{"order_id":1,"user_id":"   ","amount":300}`},
		{"invalid user", payments.ProcessPayment, `{"order_id":1,"user_id":"alice\u0000","amount":300}`},
		{"malformed result", orders.ProcessPaymentResult, `{"order_id":`},
		{"missing result order ID", orders.ProcessPaymentResult, `{"status":"PAID"}`},
		{"nonterminal status", orders.ProcessPaymentResult, `{"order_id":1,"status":"PENDING"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Invalid events must be rejected before the handler accesses the database.
			err := tc.process(context.Background(), nil, []byte(tc.payload))
			if !errors.Is(err, messaging.ErrInvalidEvent) {
				t.Fatalf("error = %v, want %v", err, messaging.ErrInvalidEvent)
			}
		})
	}
}
