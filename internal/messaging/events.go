package messaging

const (
	PaymentRequests = "payment.requests"
	PaymentResults  = "payment.results"

	Paid          = "PAID"
	PaymentFailed = "PAYMENT_FAILED"
)

type PaymentRequest struct {
	OrderID int64  `json:"order_id"`
	UserID  string `json:"user_id"`
	Amount  int64  `json:"amount"`
}

type PaymentResult struct {
	OrderID int64  `json:"order_id"`
	Status  string `json:"status"`
}
