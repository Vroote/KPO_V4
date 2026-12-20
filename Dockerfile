FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/...

FROM alpine:3.22 AS gateway
COPY --from=build /out/gateway /server
USER 65532:65532
ENTRYPOINT ["/server"]

FROM alpine:3.22 AS orders
COPY --from=build /out/orders /server
USER 65532:65532
ENTRYPOINT ["/server"]

FROM alpine:3.22 AS payments
COPY --from=build /out/payments /server
USER 65532:65532
ENTRYPOINT ["/server"]
