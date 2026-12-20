package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vyshmarket/internal/gateway"
	"vyshmarket/internal/orders"
	"vyshmarket/internal/payments"
)

func TestHandlersRejectInvalidRequests(t *testing.T) {
	// These requests should be rejected before the handler accesses the database.
	ordersHandler := orders.NewHandler(nil)
	paymentsHandler := payments.NewHandler(nil)
	cases := []struct {
		name    string
		handler http.Handler
		method  string
		path    string
		userID  string
		body    string
		status  int
	}{
		{"missing account user", paymentsHandler, http.MethodPost, "/accounts", "", "", http.StatusBadRequest},
		{"missing balance user", paymentsHandler, http.MethodGet, "/accounts/balance", "", "", http.StatusBadRequest},
		{"zero top-up", paymentsHandler, http.MethodPost, "/accounts/top-up", "alice", `{"amount":0}`, http.StatusBadRequest},
		{"fractional top-up", paymentsHandler, http.MethodPost, "/accounts/top-up", "alice", `{"amount":1.5}`, http.StatusBadRequest},
		{"negative order amount", ordersHandler, http.MethodPost, "/orders", "alice", `{"amount":-1}`, http.StatusBadRequest},
		{"trailing JSON", ordersHandler, http.MethodPost, "/orders", "alice", `{"amount":1}{}`, http.StatusBadRequest},
		{"blank orders user", ordersHandler, http.MethodGet, "/orders", "   ", "", http.StatusBadRequest},
		{"invalid order ID", ordersHandler, http.MethodGet, "/orders/invalid", "alice", "", http.StatusBadRequest},
		{"unsupported order method", ordersHandler, http.MethodDelete, "/orders/1", "alice", "", http.StatusMethodNotAllowed},
		{"unknown account path", paymentsHandler, http.MethodGet, "/accounts/unknown", "alice", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.userID != "" {
				request.Header.Set("X-User-Id", tc.userID)
			}
			if tc.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			response := httptest.NewRecorder()
			tc.handler.ServeHTTP(response, request)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.status, response.Body)
			}
			if tc.status == http.StatusBadRequest {
				var payload struct {
					Error string `json:"error"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || payload.Error == "" {
					t.Fatalf("expected a JSON error message, got %q", response.Body.String())
				}
			}
		})
	}
}

func TestGatewayRouting(t *testing.T) {
	handler, err := gateway.NewHandler("http://orders.test", "http://payments.test")
	if err != nil {
		t.Fatal(err)
	}

	// ReverseProxy uses the default transport. Replace it for this non-parallel test.
	defaultTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = defaultTransport })
	var forwarded *http.Request
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		forwarded = request
		return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: http.NoBody}, nil
	})

	cases := []struct {
		method string
		path   string
		host   string
	}{
		{http.MethodPost, "/accounts", "payments.test"},
		{http.MethodPost, "/accounts/top-up", "payments.test"},
		{http.MethodGet, "/accounts/balance", "payments.test"},
		{http.MethodPost, "/orders", "orders.test"},
		{http.MethodGet, "/orders", "orders.test"},
		{http.MethodGet, "/orders/42", "orders.test"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			forwarded = nil
			request := httptest.NewRequest(tc.method, tc.path, nil)
			request.Header.Set("X-User-Id", "alice")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusNoContent || forwarded == nil {
				t.Fatalf("request was not forwarded successfully, status = %d: %s", response.Code, response.Body)
			}
			if forwarded.URL.Host != tc.host || forwarded.URL.Path != tc.path || forwarded.Method != tc.method || forwarded.Header.Get("X-User-Id") != "alice" {
				t.Fatalf("forwarded %s %s with X-User-Id %q, want %s %s%s with X-User-Id alice", forwarded.Method, forwarded.URL, forwarded.Header.Get("X-User-Id"), tc.method, tc.host, tc.path)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (transport roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}
