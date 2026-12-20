package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type apiClient struct {
	baseURL string
	http    *http.Client
}

type accountResponse struct {
	UserID  string `json:"user_id"`
	Balance *int64 `json:"balance"`
}

type orderResponse struct {
	ID          int64  `json:"id"`
	UserID      string `json:"user_id"`
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

func TestHTTPAPI(t *testing.T) {
	client := newAPIClient(t)
	firstUser := newUserID("first")
	secondUser := newUserID("second")

	client.checkAccount(t, firstUser, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
	client.checkAccount(t, secondUser, http.MethodPost, "/accounts", "", http.StatusCreated, 0)

	client.checkAccount(t, firstUser, http.MethodPost, "/accounts/top-up", `{"amount": 2500}`, http.StatusOK, 2500)
	client.checkAccount(t, firstUser, http.MethodGet, "/accounts/balance", "", http.StatusOK, 2500)
	client.checkAccount(t, secondUser, http.MethodGet, "/accounts/balance", "", http.StatusOK, 0)

	var created orderResponse
	client.request(t, firstUser, http.MethodPost, "/orders", `{"amount": 1000, "description": "Учебник"}`, http.StatusCreated, &created)
	if created.ID <= 0 || created.UserID != firstUser || created.Amount != 1000 || created.Description != "Учебник" || created.Status != "PENDING" {
		t.Fatalf("created order = %+v, want a PENDING order for %q with amount 1000, description %q and a positive ID", created, firstUser, "Учебник")
	}

	var orders []orderResponse
	client.request(t, firstUser, http.MethodGet, "/orders", "", http.StatusOK, &orders)
	if len(orders) != 1 {
		t.Fatalf("orders for %q = %+v, want one order", firstUser, orders)
	}
	checkOrder(t, orders[0], created)

	orderPath := "/orders/" + strconv.FormatInt(created.ID, 10)
	var fetched orderResponse
	client.request(t, firstUser, http.MethodGet, orderPath, "", http.StatusOK, &fetched)
	checkOrder(t, fetched, created)

	client.request(t, secondUser, http.MethodGet, "/orders", "", http.StatusOK, &orders)
	if orders == nil || len(orders) != 0 {
		t.Fatalf("orders for %q = %#v, want an empty array", secondUser, orders)
	}

	status, body := client.do(t, secondUser, http.MethodGet, orderPath, "")
	if status != http.StatusNotFound && status != http.StatusForbidden {
		t.Fatalf("getting another user's order returned %d, want 404 or 403: %s", status, body)
	}
	client.waitForOrderStatus(t, firstUser, created.ID, "PAID")
}

func newAPIClient(t *testing.T) apiClient {
	t.Helper()
	baseURL := strings.TrimRight(os.Getenv("VYSHMARKET_URL"), "/")
	if baseURL == "" {
		t.Skip("set VYSHMARKET_URL to run HTTP integration tests")
	}
	return apiClient{baseURL: baseURL, http: &http.Client{Timeout: 5 * time.Second}}
}

func newUserID(label string) string {
	return fmt.Sprintf("test-%s-%d-%d", label, os.Getpid(), time.Now().UnixNano())
}

func (client apiClient) request(t *testing.T, userID, method, path, payload string, wantStatus int, result any) {
	t.Helper()
	status, body := client.do(t, userID, method, path, payload)
	if status != wantStatus {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, status, wantStatus, body)
	}
	if result != nil {
		if err := json.Unmarshal(body, result); err != nil {
			t.Fatalf("decode %s %s response: %v: %s", method, path, err, body)
		}
	}
}

func (client apiClient) do(t *testing.T, userID, method, path, payload string) (int, []byte) {
	t.Helper()
	status, body, err := client.send(userID, method, path, payload)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return status, body
}

func (client apiClient) send(userID, method, path, payload string) (int, []byte, error) {
	request, err := http.NewRequest(method, client.baseURL+path, strings.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	if userID != "" {
		request.Header.Set("X-User-Id", userID)
	}
	if payload != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.http.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, body, err
}

func (client apiClient) waitForHTTP(t *testing.T, userID, path string) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		status, body, err := client.send(userID, http.MethodGet, path, "")
		if err == nil && status == http.StatusOK {
			return
		}
		if (err == nil && status < http.StatusInternalServerError) || time.Now().After(deadline) {
			t.Fatalf("GET %s after Compose restart returned %d: %s (%v)", path, status, body, err)
		}
		time.Sleep(time.Second)
	}
}

func (client apiClient) waitForOrderStatus(t *testing.T, userID string, orderID int64, statuses ...string) string {
	t.Helper()
	path := "/orders/" + strconv.FormatInt(orderID, 10)
	deadline := time.Now().Add(time.Minute)
	for {
		var order orderResponse
		client.request(t, userID, http.MethodGet, path, "", http.StatusOK, &order)
		if order.ID != orderID || order.UserID != userID {
			t.Fatalf("fetched order = %+v, want order %d for %q", order, orderID, userID)
		}
		if slices.Contains(statuses, order.Status) {
			return order.Status
		}
		if order.Status != "PENDING" || time.Now().After(deadline) {
			t.Fatalf("status of order %d = %q, want one of %v", orderID, order.Status, statuses)
		}
		time.Sleep(time.Second)
	}
}

func (client apiClient) checkAccount(t *testing.T, userID, method, path, payload string, status int, balance int64) {
	t.Helper()
	var account accountResponse
	client.request(t, userID, method, path, payload, status, &account)
	if account.UserID != userID || account.Balance == nil || *account.Balance != balance {
		gotBalance, _ := json.Marshal(account.Balance)
		t.Fatalf("account = {user_id: %q, balance: %s}, want {user_id: %q, balance: %d}", account.UserID, gotBalance, userID, balance)
	}
}

func checkOrder(t *testing.T, got, created orderResponse) {
	t.Helper()
	if got.ID != created.ID || got.UserID != created.UserID || got.Amount != created.Amount || got.Description != created.Description || got.Status == "" {
		t.Fatalf("order = %+v, want ID %d, user %q, amount %d, description %q and a nonempty status", got, created.ID, created.UserID, created.Amount, created.Description)
	}
}
