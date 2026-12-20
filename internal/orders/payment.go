package orders

import (
	"context"
	"database/sql"
	"encoding/json"

	"vyshmarket/internal/messaging"
)

func ProcessPaymentResult(ctx context.Context, db *sql.DB, payload []byte) error {
	var result messaging.PaymentResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return messaging.ErrInvalidEvent
	}
	if result.OrderID <= 0 || (result.Status != messaging.Paid && result.Status != messaging.PaymentFailed) {
		return messaging.ErrInvalidEvent
	}

	_, err := db.ExecContext(ctx, `
		UPDATE orders SET status = $2 WHERE id = $1 AND status = 'PENDING'
	`, result.OrderID, result.Status)
	return err
}
