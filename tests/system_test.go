package tests

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

func TestOrderWithoutAccount(t *testing.T) {
	client := newAPIClient(t)
	userID := newUserID("no-account")
	orderID := client.createOrder(t, userID, 300)
	client.waitForOrderStatus(t, userID, orderID, "PAYMENT_FAILED")
	client.request(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusNotFound, nil)
}

func TestConcurrentTopUpsAndPayments(t *testing.T) {
	client := newAPIClient(t)
	userID := newUserID("concurrent")
	client.checkAccount(t, userID, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
	client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":1000}`, http.StatusOK, 1000)

	t.Run("concurrent operations", func(t *testing.T) {
		for i := 1; i <= 4; i++ {
			t.Run(fmt.Sprintf("top up %d", i), func(t *testing.T) {
				t.Parallel()
				client.request(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":50}`, http.StatusOK, nil)
			})
			t.Run(fmt.Sprintf("pay %d", i), func(t *testing.T) {
				t.Parallel()
				orderID := client.createOrder(t, userID, 100)
				client.waitForOrderStatus(t, userID, orderID, "PAID")
			})
		}
	})

	client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, 1000+4*50-4*100)
}

func TestConcurrentOrdersWithLimitedBalance(t *testing.T) {
	client := newAPIClient(t)
	userID := newUserID("limited-balance")
	client.checkAccount(t, userID, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
	client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":500}`, http.StatusOK, 500)

	var orderIDs [2]int64
	if !t.Run("submit both orders", func(t *testing.T) {
		for i := range orderIDs {
			t.Run(fmt.Sprintf("order %d", i+1), func(t *testing.T) {
				t.Parallel()
				orderIDs[i] = client.createOrder(t, userID, 300)
			})
		}
	}) {
		return
	}

	first := client.waitForOrderStatus(t, userID, orderIDs[0], "PAID", "PAYMENT_FAILED")
	second := client.waitForOrderStatus(t, userID, orderIDs[1], "PAID", "PAYMENT_FAILED")
	if first == second {
		t.Fatalf("both orders have status %s, want one PAID and one PAYMENT_FAILED", first)
	}
	client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, 200)
}

func TestPaymentAfterPaymentsOutage(t *testing.T) {
	client := failureTestClient(t)
	userID := newUserID("payments-outage")
	client.checkAccount(t, userID, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
	client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":1000}`, http.StatusOK, 1000)

	startPayments := stopComposeServices(t, "payments")
	orderID := client.createOrder(t, userID, 300)
	client.waitForOrderStatus(t, userID, orderID, "PENDING")

	startPayments()
	client.waitForOrderStatus(t, userID, orderID, "PAID")
	client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, 700)
}

func TestDataSurvivesComposeRestart(t *testing.T) {
	client := failureTestClient(t)
	userID := newUserID("restart")
	client.checkAccount(t, userID, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
	client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":2000}`, http.StatusOK, 2000)
	var created orderResponse
	client.request(t, userID, http.MethodPost, "/orders", `{"amount":600,"description":"Сохранённый заказ"}`, http.StatusCreated, &created)
	client.waitForOrderStatus(t, userID, created.ID, "PAID")
	client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, 1400)

	restart := stopComposeServices(t, "gateway", "orders", "payments", "orders-db", "payments-db", "rabbitmq")
	restart()

	path := "/orders/" + strconv.FormatInt(created.ID, 10)
	client.waitForHTTP(t, userID, path)
	client.waitForHTTP(t, userID, "/accounts/balance")
	var stored orderResponse
	client.request(t, userID, http.MethodGet, path, "", http.StatusOK, &stored)
	checkOrder(t, stored, created)
	if stored.Status != "PAID" {
		t.Fatalf("persisted order status = %q, want PAID", stored.Status)
	}
	client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, 1400)
	checkPaymentRecords(t, created.ID, "PAID")
}
