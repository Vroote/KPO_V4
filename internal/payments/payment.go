package payments

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"vyshmarket/internal/messaging"
	"vyshmarket/internal/outbox"
)

func ProcessPayment(ctx context.Context, db *sql.DB, payload []byte) error {
	var request messaging.PaymentRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		return messaging.ErrInvalidEvent
	}
	if request.OrderID <= 0 || request.Amount <= 0 || strings.TrimSpace(request.UserID) == "" ||
		strings.ContainsRune(request.UserID, 0) {
		return messaging.ErrInvalidEvent
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	inboxInsert, err := tx.ExecContext(ctx, `
		INSERT INTO inbox (order_id) VALUES ($1)
		ON CONFLICT (order_id) DO NOTHING
	`, request.OrderID)
	if err != nil {
		return err
	}
	inserted, err := inboxInsert.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		return tx.Commit()
	}

	debit, err := tx.ExecContext(ctx, `
		UPDATE accounts SET balance = balance - $2
		WHERE user_id = $1 AND balance >= $2
	`, request.UserID, request.Amount)
	if err != nil {
		return err
	}
	debited, err := debit.RowsAffected()
	if err != nil {
		return err
	}

	result := messaging.PaymentResult{OrderID: request.OrderID, Status: messaging.PaymentFailed}
	if debited > 0 {
		result.Status = messaging.Paid
	}

	if err := outbox.Append(ctx, tx, messaging.PaymentResults, result); err != nil {
		return err
	}
	return tx.Commit()
}
