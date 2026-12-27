FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bus-reminder ./cmd/server

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 app
COPY --from=build /bus-reminder /usr/local/bin/bus-reminder
COPY certs/orgp-root.pem /etc/bus-reminder/orgp-root.pem
COPY certs/orgp-sub.pem /etc/bus-reminder/orgp-sub.pem
ENV ORGP_CA_FILE=/etc/bus-reminder/orgp-root.pem
USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/bus-reminder"]
