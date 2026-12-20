package tests

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

func TestPaymentRequestReplay(t *testing.T) {
	client := failureTestClient(t)
	tests := []struct {
		name          string
		beforePayment int64
		afterPayment  int64
		afterReplay   int64
		status        string
	}{
		{"paid", 1000, 700, 700, "PAID"},
		{"insufficient funds", 100, 100, 1100, "PAYMENT_FAILED"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			userID := newUserID("payment")
			client.checkAccount(t, userID, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
			deposit := fmt.Sprintf(`{"amount":%d}`, tc.beforePayment)
			client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", deposit, http.StatusOK, tc.beforePayment)
			orderID := client.createOrder(t, userID, 300)
			client.waitForOrderStatus(t, userID, orderID, tc.status)
			client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, tc.afterPayment)

			if tc.afterReplay != tc.afterPayment {
				client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":1000}`, http.StatusOK, tc.afterReplay)
			}
			replayOrderEvent(t, "orders", "payment.requests", orderID)
			replayOrderEvent(t, "payments", "payment.results", orderID)

			// The later payment passes both queues after the replays.
			markerUser := newUserID("payment-marker")
			client.checkAccount(t, markerUser, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
			client.checkAccount(t, markerUser, http.MethodPost, "/accounts/top-up", `{"amount":1000}`, http.StatusOK, 1000)
			markerOrder := client.createOrder(t, markerUser, 300)
			client.waitForOrderStatus(t, markerUser, markerOrder, "PAID")

			client.waitForOrderStatus(t, userID, orderID, tc.status)
			client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, tc.afterReplay)
			checkPaymentRecords(t, orderID, tc.status)
		})
	}
}

func (client apiClient) createOrder(t *testing.T, userID string, amount int64) int64 {
	t.Helper()
	var created orderResponse
	client.request(t, userID, http.MethodPost, "/orders", fmt.Sprintf(`{"amount":%d}`, amount), http.StatusCreated, &created)
	if created.ID <= 0 || created.Status != "PENDING" {
		t.Fatalf("created order = %+v, want a positive ID and PENDING status", created)
	}
	return created.ID
}

func replayOrderEvent(t *testing.T, service, queue string, orderID int64) {
	t.Helper()
	outboxID := databaseSQL(t, service, fmt.Sprintf(`
		SELECT id FROM outbox
		WHERE queue = '%s' AND payload->'order_id' = to_jsonb(%d::bigint)
	`, queue, orderID))
	eventID, err := strconv.ParseInt(outboxID, 10, 64)
	if err != nil || eventID <= 0 {
		t.Fatalf("%s for order %d = %q, want one outbox ID", queue, orderID, outboxID)
	}
	waitForOutboxSent(t, service, eventID)
	for replay := 1; replay <= 2; replay++ {
		updated := databaseSQL(t, service, fmt.Sprintf(`
			WITH reset AS (
				UPDATE outbox SET sent_at = NULL
				WHERE id = %d AND sent_at IS NOT NULL RETURNING id
			)
			SELECT id FROM reset
		`, eventID))
		if updated != outboxID {
			t.Fatalf("%s replay %d reset event %q, want %s", queue, replay, updated, outboxID)
		}
		waitForOutboxSent(t, service, eventID)
	}
}

func checkPaymentRecords(t *testing.T, orderID int64, status string) {
	t.Helper()
	records := databaseSQL(t, "payments", fmt.Sprintf(`
		SELECT (SELECT count(*) FROM inbox WHERE order_id = %[1]d),
			count(*), min(payload->>'status')
		FROM outbox
		WHERE queue = 'payment.results' AND payload->'order_id' = to_jsonb(%[1]d::bigint)
	`, orderID))
	if records != "1\t1\t"+status {
		t.Fatalf("payment records for order %d = %q, want one inbox row and one %s result", orderID, records, status)
	}
}
