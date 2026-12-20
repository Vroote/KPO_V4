package gateway

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"

	"vyshmarket/internal/api"
)

func NewHandler(ordersURL, paymentsURL string) (http.Handler, error) {
	orders, err := proxy(ordersURL)
	if err != nil {
		return nil, fmt.Errorf("ORDERS_URL: %w", err)
	}
	payments, err := proxy(paymentsURL)
	if err != nil {
		return nil, fmt.Errorf("PAYMENTS_URL: %w", err)
	}

	mux := api.NewMux()
	mux.Handle("/orders", orders)
	mux.Handle("/orders/", orders)
	mux.Handle("/accounts", payments)
	mux.Handle("/accounts/", payments)
	return mux, nil
}

func proxy(address string) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		return nil, fmt.Errorf("expected an HTTP or HTTPS address")
	}
	return &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			api.Error(w, http.StatusBadGateway, "service unavailable")
		},
	}, nil
}
