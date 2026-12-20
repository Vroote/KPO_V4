package tests

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOrdersOutboxDuringBrokerOutage(t *testing.T) {
	client := failureTestClient(t)
	userID := newUserID("outbox")
	client.checkAccount(t, userID, http.MethodPost, "/accounts", "", http.StatusCreated, 0)
	client.checkAccount(t, userID, http.MethodPost, "/accounts/top-up", `{"amount":1500}`, http.StatusOK, 1500)

	startRabbitMQ := stopComposeServices(t, "rabbitmq")
	var created orderResponse
	client.request(t, userID, http.MethodPost, "/orders", `{"amount": 1000}`, http.StatusCreated, &created)
	if created.ID <= 0 || created.Status != "PENDING" {
		t.Fatalf("order created during outage = %+v, want a positive ID and PENDING status", created)
	}

	var stored orderResponse
	client.request(t, userID, http.MethodGet, "/orders/"+strconv.FormatInt(created.ID, 10), "", http.StatusOK, &stored)
	checkOrder(t, stored, created)
	if stored.Status != "PENDING" {
		t.Fatalf("stored order status during outage = %s, want PENDING", stored.Status)
	}

	pending := ordersSQL(t, fmt.Sprintf(`
		SELECT id, payload->>'user_id'
		FROM outbox
		WHERE queue = 'payment.requests'
			AND payload->'order_id' = to_jsonb(%d::bigint)
			AND sent_at IS NULL
	`, created.ID))
	outboxID, eventUser, _ := strings.Cut(pending, "\t")
	eventID, err := strconv.ParseInt(outboxID, 10, 64)
	if err != nil || eventID <= 0 || eventUser != userID {
		t.Fatalf("outbox for order %d = %q, want one unsent payment request for %q", created.ID, pending, userID)
	}

	startRabbitMQ()
	waitForOutboxSent(t, "orders", eventID)
	client.waitForOrderStatus(t, userID, created.ID, "PAID")
	client.checkAccount(t, userID, http.MethodGet, "/accounts/balance", "", http.StatusOK, 500)
}

func failureTestClient(t *testing.T) apiClient {
	t.Helper()
	if os.Getenv("VYSHMARKET_FAILURE_TESTS") != "1" {
		t.Skip("set VYSHMARKET_FAILURE_TESTS=1 to run failure tests in the running Compose project")
	}
	if os.Getenv("VYSHMARKET_URL") == "" {
		t.Fatal("set VYSHMARKET_URL to the running Compose gateway")
	}
	client := newAPIClient(t)
	client.request(t, "", http.MethodGet, "/healthz", "", http.StatusOK, nil)
	return client
}

func stopComposeServices(t *testing.T, services ...string) func() {
	t.Helper()
	running := compose(t, 15*time.Second, append([]string{"ps", "--status", "running", "--services"}, services...)...)
	if len(strings.Fields(running)) != len(services) {
		t.Fatalf("Compose services %v must be running before stopping them, got %q", services, running)
	}

	startArgs := append([]string{"up", "-d", "--no-recreate", "--wait", "--wait-timeout", "60"}, services...)
	started := false
	t.Cleanup(func() {
		if !started {
			if _, err := runCompose(70*time.Second, startArgs...); err != nil {
				t.Errorf("restore Compose services %v: %v", services, err)
			}
		}
	})
	compose(t, 45*time.Second, append([]string{"stop"}, services...)...)
	return func() {
		t.Helper()
		compose(t, 70*time.Second, startArgs...)
		started = true
	}
}

func waitForOutboxSent(t *testing.T, service string, eventID int64) {
	t.Helper()
	query := fmt.Sprintf("SELECT sent_at IS NOT NULL FROM outbox WHERE id = %d", eventID)
	deadline := time.Now().Add(time.Minute)
	for {
		switch found := databaseSQL(t, service, query); found {
		case "t":
			return
		case "f":
			if time.Now().After(deadline) {
				t.Fatalf("outbox event %d was not marked as sent before the timeout", eventID)
			}
			time.Sleep(time.Second)
		default:
			t.Fatalf("sent state for outbox event %d = %q, want one boolean row", eventID, found)
		}
	}
}

func ordersSQL(t *testing.T, query string) string {
	t.Helper()
	return databaseSQL(t, "orders", query)
}

func databaseSQL(t *testing.T, service, query string) string {
	t.Helper()
	return compose(t, 10*time.Second, "exec", "-T", service+"-db", "psql",
		"-X", "-U", service, "-d", service, "-v", "ON_ERROR_STOP=1",
		"-A", "-t", "-F", "\t", "-c", query)
}

func compose(t *testing.T, timeout time.Duration, args ...string) string {
	t.Helper()
	output, err := runCompose(timeout, args...)
	if err != nil {
		t.Fatal(err)
	}
	return output
}

func runCompose(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	command := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	command.Dir = ".."
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return "", fmt.Errorf("docker compose %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(output)), nil
}
