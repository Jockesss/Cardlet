FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o cardlet ./cmd/cardlet

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=builder /src/cardlet .
EXPOSE 8080
ENTRYPOINT ["./cardlet", "-web", "-addr", "0.0.0.0:8080", "-no-open"]
