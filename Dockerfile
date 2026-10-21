FROM golang:1.26.10-alpine AS builder
ENV CGO_ENABLED 0
WORKDIR /build
ADD main.go ./main.go
ADD go.mod ./go.mod
ADD go.sum ./go.sum
RUN go mod tidy
RUN go mod download
RUN go build -o main ./main.go

FROM alpine:latest as final
WORKDIR /app
COPY --from=builder /build/main /app
CMD ["./main"]